package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func escribirArchivos(t *testing.T, carpeta string, archivos map[string]string) {
	t.Helper()
	for nombre, texto := range archivos {
		ruta := filepath.Join(carpeta, nombre)
		os.MkdirAll(filepath.Dir(ruta), 0755)
		if err := os.WriteFile(ruta, []byte(texto), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

// El ejecutable de verdad, llevado a una carpeta donde no hay ni Fal ni los
// archivos que usa. Es lo que le pasa a quien lo recibe.
func TestEmpaquetar(t *testing.T) {
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	taller, otroOrdenador := t.TempDir(), t.TempDir()
	fal := filepath.Join(taller, "fal"+exe)
	if salida, err := exec.Command("go", "build", "-o", fal, ".").CombinedOutput(); err != nil {
		t.Fatalf("no compila: %s", salida)
	}
	escribirArchivos(t, taller, map[string]string{
		"juego.fal": `usa "piezas/cuentas.fal" como c
usa "saludos"
escribe saludo con (primero de argumentos)
escribe doble de c con 21
escribe lee de "nivel.txt"
escribe existe de "juego.fal"
camina de 10
termina con 3`,
		"piezas/cuentas.fal": "usa \"../comun\"\nfuncion doble con n\n devuelve n por base\nfin",
		"comun.fal":          "base es 2",
		"saludos.fal":        "funcion saludo con quien\n devuelve \"¡Hola, \" mas quien mas \"!\"\nfin",
	})
	hecho := filepath.Join(taller, "juego"+exe)
	for vez := 0; vez < 2; vez++ { // la segunda pisa la primera, que era suya
		if salida, err := exec.Command(fal, "--empaqueta", filepath.Join(taller, "juego.fal")).CombinedOutput(); err != nil {
			t.Fatalf("no empaqueta: %s", salida)
		}
	}

	llevado := filepath.Join(otroOrdenador, "juego de Ana"+exe)
	if err := os.Rename(hecho, llevado); err != nil {
		t.Fatal(err)
	}
	escribirArchivos(t, otroOrdenador, map[string]string{"nivel.txt": "nivel uno"})
	orden := exec.Command(llevado, "--version")
	orden.Dir = taller // se mira al lado del ejecutable, no desde donde se lanza
	salida, _ := orden.CombinedOutput()
	esperado := "¡Hola, --version!\n42\nnivel uno\nfalso\n"
	if strings.ReplaceAll(string(salida), "\r\n", "\n") != esperado {
		t.Errorf("esperaba %q y salio %q", esperado, salida)
	}
	if codigo := orden.ProcessState.ExitCode(); codigo != 3 {
		t.Errorf("esperaba el codigo 3 y salio %d", codigo)
	}
}

func TestEmpaquetarSeNiega(t *testing.T) {
	casos := []struct{ programa, motivo string }{
		{"x es 1\nescribe (x mas", "linea 2"},
		{`usa "no_esta.fal"`, "No encontre el archivo"},
		{"cual es \"a.fal\"\nusa cual", "No se que archivo"},
		{`usa "a" mas ".fal"`, "No se que archivo"},
		{`usa "` + filepath.ToSlash(filepath.Join(t.TempDir(), "a.fal")) + `"`, "ruta entera"},
	}
	for _, c := range casos {
		carpeta := t.TempDir()
		escribirArchivos(t, carpeta, map[string]string{"p.fal": c.programa, "a.fal": "x es 1"})
		_, err := juntarPrograma(filepath.Join(carpeta, "p.fal"))
		if err == nil || !strings.Contains(err.Error(), c.motivo) {
			t.Errorf("%q: esperaba %q y salio %v", c.programa, c.motivo, err)
		}
	}
}

func TestNoPisaLoQueNoEsSuyo(t *testing.T) {
	carpeta := t.TempDir()
	escribirArchivos(t, carpeta, map[string]string{"base": "FAL", "notas.txt": "mis notas"})
	notas := filepath.Join(carpeta, "notas.txt")
	if err := escribirPaquete(filepath.Join(carpeta, "base"), notas, &paquete{}); err == nil {
		t.Error("ha pisado un archivo que no era suyo")
	}
	if datos, _ := os.ReadFile(notas); string(datos) != "mis notas" {
		t.Errorf("las notas dicen %q", datos)
	}
}

func TestPaqueteCortado(t *testing.T) {
	carpeta := t.TempDir()
	base, hecho := filepath.Join(carpeta, "base"), filepath.Join(carpeta, "hecho")
	escribirArchivos(t, carpeta, map[string]string{"base": "FAL"})
	if err := escribirPaquete(base, hecho, &paquete{Fuente: "escribe 1"}); err != nil {
		t.Fatal(err)
	}
	datos, _ := os.ReadFile(hecho)
	casos := map[string][]byte{
		"le falta el principio":   datos[10:],
		"el tamaño es una locura": []byte(string(datos[:len(datos)-len(marcaPaquete)-8]) + "\xff\xff\xff\xff\xff\xff\xff\xff" + marcaPaquete),
		"el programa esta pisado": []byte(strings.Replace(string(datos), `"fuente"`, `xfuente"`, 1)),
	}
	for nombre, roto := range casos {
		os.WriteFile(hecho, roto, 0644)
		if p, err := leerPaquete(hecho); err == nil {
			t.Errorf("%s: lo dio por bueno, %v", nombre, p)
		}
	}
	os.WriteFile(hecho, []byte("FAL"), 0644)
	if p, err := leerPaquete(hecho); p != nil || err != nil {
		t.Errorf("sin programa dentro contesto %v %v", p, err)
	}
}
