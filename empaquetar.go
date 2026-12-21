//go:build !js

package main

// Repartir un programa como un ejecutable suelto.
//
//	fal --empaqueta juego.fal          deja juego.exe (o juego) al lado
//	fal --empaqueta juego.fal otro.exe lo deja con ese nombre
//
// No se compila nada: el resultado es una copia de Fal con el programa
// pegado detras. Windows, Mac y Linux solo cargan lo que dice la cabecera
// del ejecutable, asi que lo que sobra al final no les molesta. Al arrancar,
// Fal se mira la cola y, si encuentra un programa, lo corre en vez de
// atender a sus propias ordenes.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Lo ultimo del archivo: cuanto mide el paquete y esta marca.
const marcaPaquete = "\x00fal-paquete-v1\x00"

type paquete struct {
	Programa string            `json:"programa"`
	Fuente   string            `json:"fuente"`
	Usados   map[string]string `json:"usados,omitempty"`
}

func empaquetar(ruta, salida string) int {
	p, err := juntarPrograma(ruta)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if salida == "" {
		salida = strings.TrimSuffix(ruta, filepath.Ext(ruta))
		if runtime.GOOS == "windows" {
			salida += ".exe"
		}
	}
	yo, err := os.Executable()
	if err == nil {
		err = escribirPaquete(yo, salida, p)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "No pude crear %s: %s\n", salida, err)
		return 1
	}

	fmt.Printf("Listo: %s\n", salida)
	fmt.Println("Funciona sin tener Fal instalado, en ordenadores con " + nombreSistema() + ".")
	if len(p.Usados) > 0 {
		fmt.Printf("Lleva dentro tambien los %d archivos que usa.\n", len(p.Usados))
	}
	fmt.Println("Si tu programa lee otros archivos, reparte esos archivos junto a el.")
	return 0
}

func nombreSistema() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "macOS y chip Apple"
		}
		return "macOS y chip Intel"
	case "linux":
		if runtime.GOARCH == "arm64" {
			return "Linux en ARM"
		}
		return "Linux"
	}
	return runtime.GOOS
}

// juntarPrograma lee el programa y todo lo que pide con "usa". Se niega si
// algo esta mal escrito: quien lo reciba no puede arreglarlo.
func juntarPrograma(ruta string) (*paquete, error) {
	datos, e := os.ReadFile(ruta)
	if e != nil {
		return nil, errors.New("No pude abrir el archivo " + ruta)
	}
	fuente := quitarBOM(string(datos))
	avisarChoques(os.Stderr, filepath.Base(ruta), fuente)

	completa, e := filepath.Abs(ruta)
	if e != nil {
		return nil, e
	}
	p := &paquete{Programa: filepath.Base(ruta), Fuente: fuente, Usados: map[string]string{}}
	return p, p.anotarUsados(filepath.Dir(completa), completa, filepath.Base(ruta), fuente)
}

func (p *paquete) anotarUsados(raiz, archivo, nombre, fuente string) error {
	falla := func(err *ErrorFal) error {
		var b strings.Builder
		escribirError(&b, err, fuente)
		return errors.New(nombre + "\n" + strings.TrimRight(b.String(), "\n"))
	}
	piezas, err := leer(fuente)
	if err != nil {
		return falla(err)
	}
	if _, err := armar(piezas); err != nil {
		return falla(err)
	}

	for i, pieza := range piezas {
		alEmpezar := i == 0 || piezas[i-1].Tipo == PFinLinea
		if !alEmpezar || pieza.Tipo != PPalabra || pieza.Clave != "usa" {
			continue
		}
		pedido := piezas[i+1]
		if pedido.Tipo == PPalabra && pedido.Clave == "es" {
			continue // una variable que se llama usa
		}
		sigue := piezas[i+2]
		entero := sigue.Tipo == PFinLinea || sigue.Tipo == PFinArchivo || sigue.Clave == "como"
		if pedido.Tipo != PTexto || !entero {
			return falla(errValor(`No se que archivo es este "usa", y tiene que ir dentro.`,
				pieza.Linea, `Escribe el nombre tal cual:   usa "utiles.fal"`))
		}
		if filepath.IsAbs(pedido.Texto) {
			return falla(errValor("Ese archivo esta puesto con su ruta entera, y en otro ordenador no existira.",
				pieza.Linea, "Pon el archivo cerca de tu programa y usa solo su nombre."))
		}
		completa := filepath.Join(filepath.Dir(archivo), conExtension(pedido.Texto))
		clave := claveUsado(raiz, completa)
		if _, ya := p.Usados[clave]; ya || completa == filepath.Join(raiz, p.Programa) {
			continue
		}
		datos, e := os.ReadFile(completa)
		if e != nil {
			return falla(nuevoError(`No encontre el archivo "`+conExtension(pedido.Texto)+`".`,
				pieza.Linea, "", ClaseArchivo))
		}
		texto := quitarBOM(string(datos))
		p.Usados[clave] = texto
		if err := p.anotarUsados(raiz, completa, clave, texto); err != nil {
			return err
		}
	}
	return nil
}

func escribirPaquete(base, salida string, p *paquete) error {
	// Sin esto, "fal --empaqueta notas.fal notas.txt" te borraria las notas.
	if info, e := os.Stat(salida); e == nil {
		if info.IsDir() {
			return errors.New("ya hay una carpeta con ese nombre")
		}
		if viejo, _ := leerPaquete(salida); viejo == nil {
			return errors.New("ya hay un archivo con ese nombre y no es un programa empaquetado")
		}
	}

	fal, e := os.ReadFile(base)
	if e != nil {
		return e
	}
	dentro, e := json.Marshal(p)
	if e != nil {
		return e
	}
	b := bytes.NewBuffer(fal)
	b.Write(dentro)
	binary.Write(b, binary.LittleEndian, uint64(len(dentro)))
	b.WriteString(marcaPaquete)
	return os.WriteFile(salida, b.Bytes(), 0755)
}

// leerPaquete devuelve el programa que lleva pegado un ejecutable, o nada.
func leerPaquete(ruta string) (*paquete, error) {
	f, e := os.Open(ruta)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}

	cola := make([]byte, 8+len(marcaPaquete))
	hasta := info.Size() - int64(len(cola))
	if hasta < 0 {
		return nil, nil
	}
	if _, e := f.ReadAt(cola, hasta); e != nil {
		return nil, e
	}
	if string(cola[8:]) != marcaPaquete {
		return nil, nil
	}
	largo := binary.LittleEndian.Uint64(cola)
	if largo > uint64(hasta) {
		return nil, errors.New("el programa que lleva dentro esta cortado")
	}
	var p paquete
	e = json.NewDecoder(io.NewSectionReader(f, hasta-int64(largo), int64(largo))).Decode(&p)
	if e != nil {
		return nil, errors.New("el programa que lleva dentro esta estropeado")
	}
	return &p, nil
}

func ejecutarPaquete(p *paquete, yo string, args []string) int {
	in := nuevoInterprete(filepath.Dir(yo), args)
	in.raiz, in.dentro = in.carpeta, p.Usados
	alSalir = func() { esperarAntesDeCerrar(in) }
	defer func() { alSalir() }()
	return ejecutarFuente(in, p.Fuente, strings.TrimSuffix(yo, filepath.Ext(yo)))
}

// Con doble clic, Windows abre una ventana para el programa y la cierra en
// cuanto acaba: se ve un parpadeo y nada mas.
func esperarAntesDeCerrar(in *Interprete) {
	if !consolaSoloMia() {
		return
	}
	fmt.Print("\nPulsa Intro para cerrar.")
	in.entrada.ReadString('\n')
}
