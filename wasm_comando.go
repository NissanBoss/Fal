//go:build !js

package main

// "fal --web": compilar un programa para una pagina. Deja el .wasm y, al
// lado, el abrefal.js que lo carga.

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed wasm/abrefal.js
var abreFal []byte

func compilarParaLaWeb(ruta string) int {
	contenido, e := os.ReadFile(ruta)
	if e != nil {
		fmt.Fprintf(os.Stderr, "No pude abrir el archivo %s\n", ruta)
		return 1
	}
	fuente := quitarBOM(string(contenido))
	carpeta := filepath.Dir(ruta)
	avisarChoques(os.Stderr, filepath.Base(ruta), fuente)
	modulo, err := compilarWeb(fuente, leerDesde(carpeta))
	if err != nil {
		mostrarError(err, fuente)
		return 1
	}
	destino := strings.TrimSuffix(ruta, filepath.Ext(ruta)) + ".wasm"
	cargador := filepath.Join(carpeta, "abrefal.js")
	for _, a := range []struct {
		ruta      string
		contenido []byte
	}{{destino, modulo}, {cargador, abreFal}} {
		if e := os.WriteFile(a.ruta, a.contenido, 0644); e != nil {
			fmt.Fprintf(os.Stderr, "No pude guardar %s\n", a.ruta)
			return 1
		}
	}
	fmt.Printf("Listo: %s (%d bytes), y %s para abrirlo desde la pagina.\n", destino, len(modulo), cargador)
	return 0
}
