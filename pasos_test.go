package main

import (
	"fmt"
	"strings"
	"testing"
)

// recorrer apunta en que linea se para el programa y que variables se ven.
func recorrer(t *testing.T, fuente string) []string {
	t.Helper()
	in := nuevoInterprete(".", nil)
	in.salida = &salidaMuda{}
	in.conEntrada(strings.NewReader(""))
	var pasos []string
	in.alPaso = func(ln int, mem *Memoria) {
		var niveles []string
		for _, n := range in.variablesA(mem) {
			var vars []string
			for _, v := range n.Variables {
				vars = append(vars, v.Nombre+"="+v.Valor)
			}
			niveles = append(niveles, n.Nombre+"("+strings.Join(vars, " ")+")")
		}
		pasos = append(pasos, fmt.Sprintf("%d %s", ln, strings.Join(niveles, " ")))
	}
	if err := correrFuente(in, fuente); err != nil {
		pasos = append(pasos, "error "+itoa(err.Linea))
	}
	return pasos
}

type salidaMuda struct{ strings.Builder }

func (s *salidaMuda) Flush() error { return nil }

func TestPasoAPaso(t *testing.T) {
	casos := []struct {
		nombre, programa string
		esperado         []string
	}{
		{"un bucle vuelve a su linea tras cada vuelta",
			"x es 1\nmientras x es menor que 3\n    x es x mas 1\nfin\nescribe x",
			[]string{"1 ()", "2 (x=1)", "3 (x=1)", "2 (x=2)", "3 (x=2)", "2 (x=3)", "5 (x=3)"}},
		{"para cada enseña la variable de la vuelta",
			"para cada n desde 1 hasta 2\n    escribe n\nfin",
			[]string{"1 ()", "2 (n=1)", "1 (n=1)", "2 (n=2)", "1 (n=2)"}},
		{"dentro de una funcion se ven las suyas y las de fuera",
			"funcion doble con n\n    r es n por 2\n    devuelve r\nfin\na es 4\nescribe doble con a",
			[]string{"5 ()", "6 (a=4)", "2 doble(n=4) (a=4)", "3 doble(n=4 r=8) (a=4)"}},
		{"una funcion que nacio dentro de otra ve lo que recuerda",
			"funcion crea con n\n    devuelve funcion\n        devuelve n\n    fin\nfin\nf es crea con 5\nescribe f",
			[]string{"6 ()", "2 crea(n=5) ()", "7 (f=una funcion)",
				"3 una funcion sin nombre() donde nacio(n=5) (f=una funcion)"}},
		{"si no si pasa por su linea",
			"x es 2\nsi x es 1\n    escribe 1\nsi no si x es 2\n    escribe 2\nfin",
			[]string{"1 ()", "2 (x=2)", "4 (x=2)", "5 (x=2)"}},
		{"se para en la linea que falla",
			"x es 1\nescribe xx", []string{"1 ()", "2 (x=1)", "error 2"}},
		{"pi solo sale si es tuyo",
			"pi es 3\nescribe pi", []string{"1 ()", "2 (pi=3)"}},
	}
	for _, c := range casos {
		if salio := recorrer(t, c.programa); strings.Join(salio, "|") != strings.Join(c.esperado, "|") {
			t.Errorf("%s\n  esperaba %q\n  y salio  %q", c.nombre, c.esperado, salio)
		}
	}
}

// Mirar las variables no puede ejecutar nada del programa ni quedarse
// colgado, sea lo que sea lo que haya guardado.
func TestMirarNoEjecuta(t *testing.T) {
	pasos := recorrer(t, `tipo Ruidoso con a
    funcion texto
        escribe "no deberia oirse"
        devuelve "ruido"
    fin
fin
r es nuevo Ruidoso con 1
z es 0`)
	if ultimo := pasos[len(pasos)-1]; ultimo != "8 (r=Ruidoso(a: 1))" {
		t.Errorf("salio %q", ultimo)
	}

	pasos = recorrer(t, "l es lista con 1\nagrega l a l\nz es 0")
	if ultimo := pasos[len(pasos)-1]; !strings.HasPrefix(ultimo, "3 (l=[1, [1, [1") {
		t.Errorf("salio %q", ultimo)
	}

	pasos = recorrer(t, "l es rango de 100000\nz es 0")
	if ultimo := pasos[len(pasos)-1]; len(ultimo) > largoMuestra+40 {
		t.Errorf("la lista se manda casi entera: %d letras", len(ultimo))
	}
}
