package main

// Memoria, entorno y estado del interprete.

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const limiteLlamadas = 3000

// Memoria

type Memoria struct {
	datos       map[string]Valor
	padre       *Memoria
	esFuncion   bool
	compartidas map[string]bool
}

func nuevaMemoria(padre *Memoria, esFuncion bool) *Memoria {
	return &Memoria{datos: map[string]Valor{}, padre: padre, esFuncion: esFuncion}
}

func (m *Memoria) existe(n string) bool {
	for l := m; l != nil; l = l.padre {
		if _, hay := l.datos[n]; hay {
			return true
		}
	}
	return false
}

func (m *Memoria) leer(n string) (Valor, bool) {
	for l := m; l != nil; l = l.padre {
		if v, hay := l.datos[n]; hay {
			return v, true
		}
	}
	return nil, false
}

func (m *Memoria) raiz() *Memoria {
	l := m
	for l.padre != nil {
		l = l.padre
	}
	return l
}

func (m *Memoria) declararCompartida(n string) {
	if m.compartidas == nil {
		m.compartidas = map[string]bool{}
	}
	m.compartidas[n] = true
}

// guardar deja lo que escribes DENTRO de la funcion donde estas, salvo que
// hayas dicho "comparte". Sin esto, una funcion podria pisar las variables
// de fuera sin avisar, que es el peor tipo de error: el que no se ve.
func (m *Memoria) guardar(n string, v Valor) {
	if m.compartidas[n] {
		for l := m.padre; l != nil; l = l.padre {
			if _, hay := l.datos[n]; hay {
				l.datos[n] = v
				return
			}
		}
		m.raiz().datos[n] = v
		return
	}
	for l := m; l != nil; l = l.padre {
		if _, hay := l.datos[n]; hay {
			l.datos[n] = v
			return
		}
		if l.esFuncion {
			break
		}
	}
	m.datos[n] = v
}

func (m *Memoria) nombres() []string {
	vistos := map[string]bool{}
	var salida []string
	for l := m; l != nil; l = l.padre {
		for n := range l.datos {
			if !vistos[n] {
				vistos[n] = true
				salida = append(salida, n)
			}
		}
	}
	return salida
}

// Salida es a donde escribe el programa. En el escritorio y en las pruebas
// es un bufio.Writer de toda la vida. En el navegador es algo que manda cada
// trozo a la pagina segun se escribe, para que se vea en vivo y no de golpe
// al terminar.
type Salida interface {
	WriteString(string) (int, error)
	Flush() error
}

// Señales de control (no son errores)

type senal int

const (
	sigNada senal = iota
	sigDetente
	sigContinua
	sigDevuelve
)

type resultado struct {
	sig   senal
	valor Valor
}

var seguir = resultado{}

// El interprete

type Interprete struct {
	global     *Memoria
	funciones  map[string]*Funcion
	tipos      map[string]*Tipo
	carpeta    string
	argumentos []string
	cargados   map[string]Valor

	// En un programa empaquetado, los archivos de "usa" van dentro del
	// ejecutable. Las claves son sus rutas vistas desde raiz.
	raiz   string
	dentro map[string]string

	pila []Marco

	// Tope de tiempo. En el navegador hace falta: sin el, un bucle sin
	// salida colgaria la pestaña. Con la hora a cero no se comprueba nada,
	// que es como corre en el escritorio.
	limite    time.Time
	pasos     int
	tipoError *Tipo
	salida    Salida
	entrada   *bufio.Reader
	tortuga   *Tortuga

	// teclado dice si "tecla" le pregunta al teclado de verdad. Cuando esta
	// apagado, las pulsaciones se sacan del mismo texto que lee "pregunta".
	// Eso es lo que permite escribir una partida de antemano y repetirla
	// igual, y sin ello un juego no habria forma de probarlo.
	teclado bool

	// alPaso, si hay alguien mirando, se llama antes de cada linea y no
	// vuelve hasta que esa persona quiere seguir. Vacio, no cuesta nada.
	alPaso func(ln int, mem *Memoria)
}

// deFabrica son los numeros que ya estan puestos al empezar, con muchos
// decimales para que se guarden como fraccion exacta.
var deFabrica = map[string]string{
	"pi": "3.14159265358979323846",
	"e":  "2.71828182845904523536",
}

// conEntrada cambia de donde lee el programa, y de paso apaga el teclado: si
// el texto se lo estamos dando nosotros, las teclas tienen que salir de ahi
// tambien y no del teclado de quien haya lanzado esto.
func (in *Interprete) conEntrada(r io.Reader) {
	in.entrada = bufio.NewReader(r)
	in.teclado = false
}

func nuevoInterprete(carpeta string, args []string) *Interprete {
	in := &Interprete{
		global:     nuevaMemoria(nil, false),
		funciones:  map[string]*Funcion{},
		tipos:      map[string]*Tipo{},
		carpeta:    carpeta,
		argumentos: args,
		cargados:   map[string]Valor{},
		salida:     bufio.NewWriter(os.Stdout),
		entrada:    bufio.NewReader(os.Stdin),
		tortuga:    nuevaTortuga(),
		teclado:    hayTecladoDeVerdad(),
	}
	in.tipoError = &Tipo{Nombre: "Error", Propios: []string{"mensaje", "clase", "linea", "pista"},
		Metodos: map[string]*Funcion{}, EsError: true}
	in.tipos["error"] = in.tipoError
	for nombre, texto := range deFabrica {
		in.global.datos[nombre], _ = NumDesdeTexto(texto)
	}
	interpreteActual = in
	return in
}

func (in *Interprete) rutaDe(r string) string {
	if filepath.IsAbs(r) {
		return r
	}
	return filepath.Join(in.carpeta, r)
}

// escribir manda el texto y su salto de linea de una sola vez. En el
// navegador cada escritura es un mensaje que cruza del worker a la pagina,
// asi que mandarlos por separado costaba el doble de mensajes para nada.
func (in *Interprete) escribir(s string, salto bool) {
	if salto {
		s += "\n"
	}
	in.salida.WriteString(s)
}

func (in *Interprete) preguntar(mensaje string) (string, bool) {
	in.salida.WriteString(mensaje)
	in.salida.Flush()
	linea, err := in.entrada.ReadString('\n')
	if err != nil && linea == "" {
		return "", false
	}
	return strings.TrimRight(linea, "\r\n"), true
}

func (in *Interprete) correr(instrucciones []Instruccion) *ErrorFal {
	if err := in.registrar(instrucciones); err != nil {
		return err
	}
	for _, ins := range instrucciones {
		switch ins.(type) {
		case *InsFuncion, *InsTipo:
			continue
		}
		if _, err := in.ejecutar(ins, in.global); err != nil {
			return err
		}
	}
	return nil
}

// registrar apunta funciones y tipos antes de empezar, para poder usarlos
// desde arriba del archivo aunque esten definidos mas abajo.
func (in *Interprete) registrar(instrucciones []Instruccion) *ErrorFal {
	for _, ins := range instrucciones {
		switch x := ins.(type) {
		case *InsFuncion:
			in.funciones[x.Nombre] = &Funcion{Nombre: x.Nombre, Parametros: x.Parametros,
				Cuerpo: x.Cuerpo, Entorno: in.global}
		case *InsTipo:
			metodos := map[string]*Funcion{}
			for _, m := range x.Metodos {
				metodos[m.Nombre] = &Funcion{Nombre: m.Nombre, Parametros: m.Parametros,
					Cuerpo: m.Cuerpo, Entorno: in.global}
			}
			var madre *Tipo
			if x.Madre != "" {
				m, hay := in.tipos[x.Madre]
				if !hay {
					return nuevoError(`No conozco ningun tipo llamado "`+x.Madre+`" para heredar.`,
						x.Ln, sugerirDeMapaTipos(x.Madre, in.tipos), ClaseNombre)
				}
				madre = m
			}
			in.tipos[x.Nombre] = &Tipo{Nombre: x.Escrito, Propios: x.Campos,
				Metodos: metodos, Madre: madre}
		}
	}
	return nil
}

func (in *Interprete) ejecutarBloque(cuerpo []Instruccion, mem *Memoria) (resultado, *ErrorFal) {
	for _, ins := range cuerpo {
		r, err := in.ejecutar(ins, mem)
		if err != nil {
			return seguir, err
		}
		if r.sig != sigNada {
			return r, nil
		}
	}
	return seguir, nil
}

// sinTiempo corta los bucles eternos. Mirar el reloj en cada vuelta
// costaria caro, asi que solo se comprueba de vez en cuando.
func (in *Interprete) sinTiempo(ln int) *ErrorFal {
	if in.limite.IsZero() {
		return nil
	}
	in.pasos++
	if in.pasos%2048 != 0 {
		return nil
	}
	if time.Now().After(in.limite) {
		return nuevoError("El programa lleva demasiado rato dando vueltas.", ln,
			"Comprueba que el bucle tenga forma de terminar.", ClaseLimite)
	}
	return nil
}

// bucle ejecuta el cuerpo y dice si hay que seguir dando vueltas.
func (in *Interprete) bucle(cuerpo []Instruccion, mem *Memoria, ln int) (bool, resultado, *ErrorFal) {
	if err := in.sinTiempo(0); err != nil {
		return false, seguir, err
	}
	r, err := in.ejecutarBloque(cuerpo, mem)
	if err != nil {
		return false, seguir, err
	}
	switch r.sig {
	case sigDetente:
		return false, seguir, nil
	case sigDevuelve:
		return false, r, nil
	}
	// Se vuelve a la linea del bucle, y quien va paso a paso tiene que verlo:
	// es lo que mas cuesta entender al empezar.
	in.paso(ln, mem)
	return true, seguir, nil
}

func (in *Interprete) objetoError(e *ErrorFal) *Objeto {
	o := &Objeto{Tipo: in.tipoError, Campos: map[string]Valor{}}
	o.Pon("mensaje", e.Mensaje)
	o.Pon("clase", string(e.Clase))
	o.Pon("linea", Entero(int64(e.Linea)))
	o.Pon("pista", e.Pista)
	return o
}

func sugerirDeMapaTipos(nombre string, tipos map[string]*Tipo) string {
	var claves []string
	for k := range tipos {
		claves = append(claves, k)
	}
	sort.Strings(claves)
	if s := sugerir(nombre, claves); s != "" {
		return s
	}
	return "El tipo del que se hereda tiene que estar definido antes."
}
