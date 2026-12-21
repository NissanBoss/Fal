package main

// Ver el programa avanzar linea a linea, con las variables al lado.
//
// No es un depurador con puntos de parada: es para quien esta aprendiendo y
// quiere ver que un bucle vuelve arriba, o de donde sale el valor que no
// esperaba. Hoy solo lo usa el navegador (ver web.go).

import (
	"sort"
	"strings"
)

// Lo que cabe de un valor en el panel. Una lista de diez mil numeros se
// mandaria entera a la pagina en cada linea.
const largoMuestra = 160

// El nivel de en medio, cuando una funcion nacio dentro de otra y recuerda
// las variables de aquella.
const dondeNacio = "donde nacio"

type variableVista struct{ Nombre, Valor string }

// nivelVisto son las variables de un sitio: las de una funcion o, sin
// nombre, las del programa.
type nivelVisto struct {
	Nombre    string
	Variables []variableVista
}

func (in *Interprete) paso(ln int, mem *Memoria) {
	if in.alPaso != nil {
		in.alPaso(ln, mem)
	}
}

// variablesA devuelve lo que se ve desde donde va el programa, de dentro
// hacia fuera.
func (in *Interprete) variablesA(mem *Memoria) []nivelVisto {
	var niveles []nivelVisto
	for m := mem; m != nil; m = m.padre {
		nivel := nivelVisto{}
		if m == mem && m.esFuncion && len(in.pila) > 0 {
			nivel.Nombre = in.pila[len(in.pila)-1].Nombre
		} else if m.esFuncion {
			nivel.Nombre = dondeNacio
		}
		nombres := make([]string, 0, len(m.datos))
		for n, v := range m.datos {
			if n == "_tipo_actual" || (m.padre == nil && esDeFabrica(n, v)) {
				continue
			}
			nombres = append(nombres, n)
		}
		sort.Strings(nombres)
		for _, n := range nombres {
			nivel.Variables = append(nivel.Variables, variableVista{n, muestra(m.datos[n])})
		}
		niveles = append(niveles, nivel)
	}
	return niveles
}

func esDeFabrica(n string, v Valor) bool {
	texto, hay := deFabrica[n]
	if !hay {
		return false
	}
	original, _ := NumDesdeTexto(texto)
	return sonIguales(v, original)
}

// muestra no usa textoDe a proposito. Esa llama a la funcion "texto" del
// tipo si la tiene, y mirar una variable acabaria ejecutando el programa. Y
// con una lista metida dentro de si misma no volveria nunca.
func muestra(v Valor) string {
	var b strings.Builder
	mostrarEn(&b, v)
	r := []rune(b.String())
	if len(r) > largoMuestra {
		return string(r[:largoMuestra]) + "…"
	}
	return string(r)
}

func mostrarEn(b *strings.Builder, v Valor) {
	// Cada nivel escribe al menos su corchete, asi que parar por largo
	// tambien para la lista que se contiene.
	if b.Len() > largoMuestra*4 {
		return
	}
	varios := func(abre, cierra string, cuantos int, uno func(int)) {
		b.WriteString(abre)
		for i := 0; i < cuantos && b.Len() <= largoMuestra*4; i++ {
			if i > 0 {
				b.WriteString(", ")
			}
			uno(i)
		}
		b.WriteString(cierra)
	}

	switch x := v.(type) {
	case string:
		r := []rune(x)
		if len(r) > largoMuestra {
			r = r[:largoMuestra]
		}
		b.WriteString(`"` + strings.ReplaceAll(string(r), "\n", "↵") + `"`)
	case *Lista:
		varios("[", "]", len(x.Datos), func(i int) { mostrarEn(b, x.Datos[i]) })
	case *Conjunto:
		elementos := x.Elementos()
		varios("{", "}", len(elementos), func(i int) { mostrarEn(b, elementos[i]) })
	case *Dicc:
		varios("{", "}", len(x.Claves), func(i int) {
			mostrarEn(b, x.Crudas[x.Claves[i]])
			b.WriteString(": ")
			mostrarEn(b, x.Datos[x.Claves[i]])
		})
	case *Objeto:
		varios(x.Tipo.Nombre+"(", ")", len(x.Orden), func(i int) {
			b.WriteString(x.Orden[i] + ": ")
			mostrarEn(b, x.Campos[x.Orden[i]])
		})
	case *Funcion:
		if x.Nombre == "" {
			b.WriteString("una funcion")
		} else {
			b.WriteString("la funcion " + x.Nombre)
		}
	default:
		b.WriteString(textoDe(v))
	}
}
