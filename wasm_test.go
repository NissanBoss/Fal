package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// correrEnNode compila el programa para la web y lo abre con el mismo
// abrefal.js que usan las paginas. llamadas es lo que haria la pagina despues,
// con el programa en p. Lo que falla sale en la ultima linea, tras "X ".
func correrEnNode(t *testing.T, programa, llamadas string, archivos map[string]string) string {
	t.Helper()
	node, e := exec.LookPath("node")
	if e != nil {
		t.Skip("no hay node instalado")
	}
	modulo, err := compilarWeb(programa, leerDe(archivos))
	if err != nil {
		t.Fatalf("no compila: %s (linea %d)", err.Mensaje, err.Linea)
	}
	carpeta := t.TempDir()
	guion := string(abreFal) + `
const escribe = (t) => process.stdout.write(t);
abreFal(require("fs").readFileSync("programa.wasm"), { escribe })
  .then((p) => {` + llamadas + `})
  .catch((e) => escribe("X " + e.message));
`
	for nombre, contenido := range map[string][]byte{"programa.wasm": modulo, "guion.js": []byte(guion)} {
		if e := os.WriteFile(filepath.Join(carpeta, nombre), contenido, 0644); e != nil {
			t.Fatal(e)
		}
	}
	ctx, cancelar := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelar()
	orden := exec.CommandContext(ctx, node, "guion.js")
	orden.Dir = carpeta
	var salida, quejas bytes.Buffer
	orden.Stdout, orden.Stderr = &salida, &quejas
	if e := orden.Run(); e != nil {
		t.Fatalf("node: %v\n%s\n%s", e, salida.String(), quejas.String())
	}
	return strings.TrimRight(salida.String(), "\n")
}

// Lo que saben hacer los dos tiene que salir igual en los dos.
func TestWebComoElInterprete(t *testing.T) {
	programa := `
funcion fib con n
    si n es menor que 2
        devuelve n
    fin
    devuelve (fib con n menos 1) mas (fib con n menos 2)
fin
funcion no_devuelve
    x es 1
fin
funcion primero_que_pasa con tope
    para cada i desde 1 hasta 100
        si i por i es mayor que tope
            devuelve i
        fin
    fin
    devuelve 0 menos 1
fin
funcion dice con que
    escribe que
    devuelve verdadero
fin
contador es 0
funcion cuenta_una
    comparte contador
    contador es contador mas 1
fin

escribe fib con 20
escribe no_devuelve
escribe primero_que_pasa con 50
escribe primero_que_pasa con 100000
repite 3 veces
    cuenta_una
fin
escribe contador

para cada i desde 10 hasta 1 de 3
    escribe i sin salto
    escribe " " sin salto
fin
escribe
para cada i desde 1 hasta 10 de menos 4
    escribe i
    i es 100
fin
para cada i desde 5 hasta 5
    escribe i
fin
para cada i desde 1 hasta 3
    para cada j desde 1 hasta 3
        si j es 2
            continua
        fin
        si i es 3
            detente
        fin
        escribe i por 10 mas j
    fin
    k es 0
    mientras verdadero
        k es k mas 1
        si k es mayor que i
            detente
        fin
    fin
    escribe k
fin
repite 0 veces
    escribe "nunca"
fin

escribe 17 resto 5
escribe (0 menos 17) resto 5
escribe 17 resto menos 5
escribe 84 entre menos 7
escribe 3000000000 por 3000000000
escribe menos 3037000499 por 3037000499
escribe 9223372036854775807
escribe menos 9223372036854775807 menos 1
escribe (menos 9223372036854775807 menos 1) resto menos 1
escribe 4611686018427387904 por menos 2

escribe verdadero y no falso
escribe falso y (dice con "no se llega")
escribe verdadero o (dice con "tampoco")
escribe falso o (dice con "aqui si")
escribe 3 es 3
escribe 3 es "3"
escribe nada es falso
escribe "sol" es "sol"
escribe "sol" es "luna"
escribe "" es ""
escribe 3 no es igual a 4
escribe 3 es mayor o igual que 3
escribe menos 4 es menor que menos 5
escribe "ñandú y pingüino"
escribe largo de "abc"
`
	esperado, err := ejecutarEnMemoria(programa)
	if err != nil {
		t.Fatalf("el interprete falla: %s (linea %d)", err.Mensaje, err.Linea)
	}
	if salida := correrEnNode(t, programa, "", nil); salida != esperado {
		t.Errorf("el interprete dice:\n%s\n\ny en la web sale:\n%s", esperado, salida)
	}
}

func TestWebRegiones(t *testing.T) {
	salida := correrEnNode(t, `
usa "cuadrados.fal"
bytes es reserva con 5 y 1
pares es reserva con 5 y 2
dobles es reserva con 5 y 4
enteros es reserva con 5
vacia es reserva con 0
para cada i desde 1 hasta 5
    elemento i de bytes es 250 mas i
    elemento i de pares es 65530 mas i
    elemento i de dobles es 4294967290 mas i
    elemento i de enteros es menos i
fin
elemento menos 1 de enteros es menos 9223372036854775807 menos 1
escribe elemento 5 de bytes
escribe elemento menos 5 de bytes
escribe elemento 5 de pares
escribe elemento 5 de dobles
escribe elemento 1 de enteros
escribe elemento 5 de enteros
escribe largo de vacia
escribe enteros

# Mas de una pagina de wasm: tiene que crecer, venir a cero y no mover lo de antes.
grande es reserva con 100000
suma es 0
para cada x en grande
    suma es suma mas x
fin
escribe suma
elemento 100000 de grande es cuadrado de 12
escribe elemento menos 1 de grande
escribe elemento 1 de bytes
repite 2 veces
    para cada letra en "ñ!"
        escribe letra sin salto
        escribe " " sin salto
    fin
fin
escribe
escribe bytes es bytes
escribe bytes es enteros
escribe producto_cuadruple con 9223372036854775807 y 3
escribe suma_cuadruple con 9223372036854775807 y 1
escribe o_exclusivo_cuadruple con menos 1 y 255
escribe gira_cuadruple con menos 9223372036854775807 y 1
escribe mitad_baja de (menos 1)
escribe mitad_alta de (menos 1)
escribe cociente con menos 17 y 5
escribe milisegundos es mayor o igual que 0
`, "", map[string]string{"cuadrados.fal": "funcion cuadrado con n\n    devuelve n por n\nfin\nfuncion de_sobra\n    devuelve 1\nfin"})
	esperado := `255
251
65535
4294967295
-1
-9223372036854775808
0
una region de 5 elementos
0
144
251
195 177 33 195 177 33 
verdadero
falso
9223372036854775805
-9223372036854775808
-256
3
4294967295
4294967295
-3
verdadero`
	if salida != esperado {
		t.Errorf("salio:\n%s", salida)
	}
}

// Las que solo se guardan una vez al principio van escritas en el codigo. Las
// demas no pueden, aunque lo parezcan.
func TestWebFijas(t *testing.T) {
	salida := correrEnNode(t, `
usa "lee.fal"
TOPE es 3
FONDO es menos 9223372036854775807
SI_O_NO es verdadero
SALUDO es "hola"
NADIE es nada
cambia es 1
repetida es 1
repetida es 2
compartida es 5
otra es 6
corta es reserva con TOPE por 2 y 1
cambiada es reserva con 2 y 1
funcion mueve
    comparte compartida y otra
    compartida es compartida mas 1
    otra es "texto"
fin
funcion tapada con TOPE
    devuelve TOPE
fin
funcion tapada_dentro
    corta es "ab"
    devuelve elemento 2 de corta
fin
funcion lee_tarde
    devuelve tarde
fin
escribe lee_tarde
tarde es 8
escribe lee_tarde
cambia es 2
mueve
cambiada es reserva con 2
elemento 2 de cambiada es menos 7
elemento menos 1 de corta es 200
escribe TOPE por TOPE
escribe FONDO
escribe SI_O_NO y verdadero
escribe SALUDO
escribe NADIE
escribe cambia
escribe repetida
escribe compartida
escribe otra
escribe elemento 2 de cambiada
escribe elemento 6 de corta
escribe largo de corta
escribe tapada con 40
escribe tapada_dentro
escribe lee_de_fuera
elemento 1 de corta es 256
`, "", map[string]string{"lee.fal": "funcion lee_de_fuera\n    devuelve TOPE mas elemento 6 de corta\nfin"})
	esperado := "nada\n8\n9\n-9223372036854775807\nverdadero\nhola\nnada\n2\n2\n6\ntexto\n-7\n200\n6\n40\n98\n203\n" +
		"X Ese numero no cabe en un elemento de esta region."
	if !strings.HasPrefix(salida, esperado) {
		t.Errorf("salio:\n%s", salida)
	}
}

func TestWebRevienta(t *testing.T) {
	limite := "x es 9223372036854775807\nm es menos x menos 1\nr es reserva con 3 y 1\n"
	casos := []struct{ programa, aviso string }{
		{"escribe x mas 1", "no cabe en un numero de 64 bits"},
		{"escribe m menos 1", "no cabe en un numero de 64 bits"},
		{"escribe 0 menos m", "no cabe en un numero de 64 bits"},
		{"escribe 3037000500 por 3037000500", "no cabe en un numero de 64 bits"},
		{"escribe m por menos 1", "no cabe en un numero de 64 bits"},
		{"escribe menos 1 por m", "no cabe en un numero de 64 bits"},
		{"escribe m entre menos 1", "no cabe en un numero de 64 bits"},
		{"escribe cociente con m y menos 1", "no cabe en un numero de 64 bits"},
		{"escribe 1 entre 0", "No se puede dividir entre cero"},
		{"escribe 1 resto 0", "No se puede dividir entre cero"},
		{"escribe 7 entre 2", "La division no da exacta"},
		{"escribe elemento 4 de r", "No hay ningun elemento en esa posicion"},
		{"escribe elemento 0 de r", "No hay ningun elemento en esa posicion"},
		{"escribe elemento menos 4 de r", "No hay ningun elemento en esa posicion"},
		{"escribe elemento m de r", "No hay ningun elemento en esa posicion"},
		{"escribe elemento 4294967297 de r", "No hay ningun elemento en esa posicion"},
		{"escribe elemento verdadero de r", "La posicion de un elemento tiene que ser un numero"},
		{"escribe elemento 1 de 5", "Solo se pueden sacar elementos"},
		{"elemento 1 de r es 256", "no cabe en un elemento"},
		{"elemento 1 de r es menos 1", "no cabe en un elemento"},
		{"elemento 1 de r es \"a\"", "solo se guardan numeros"},
		{"elemento 1 de \"hola\" es 3", "no se pueden cambiar"},
		{"escribe 1 mas \"a\"", "el segundo no lo es"},
		{"escribe nada es menor que 3", "compara numeros"},
		{"si 1\nfin", "verdadero o falso"},
		{"escribe reserva con menos 1", "No hay memoria"},
		{"repite 9 veces\n    b es reserva con 100000000\nfin", "No hay memoria"},
		{"para cada i desde 1 hasta 5 de 0\nfin", "no puede ser 0"},
		{"falla \"se acabo\"", "se acabo\n\nlinea 4 |  falla"},
		{"funcion sin_fin con n\n    devuelve (sin_fin con n) mas 1\nfin\nescribe sin_fin con 1", "se llama a si misma"},
	}
	for _, caso := range casos {
		salida := correrEnNode(t, limite+caso.programa, "", nil)
		if !strings.HasPrefix(salida, "X ") || !strings.Contains(salida, caso.aviso) {
			t.Errorf("%s\n  esperaba %q y salio:\n%s", caso.programa, caso.aviso, salida)
		}
	}
}

func TestWebDesdeLaPagina(t *testing.T) {
	salida := correrEnNode(t, `
puntos es 0
funcion apunta con cuantos y doble
    comparte puntos
    si doble
        cuantos es cuantos por 2
    fin
    puntos es puntos mas cuantos
    devuelve puntos
fin
funcion saluda
    devuelve "hola, ñu"
fin
funcion gana
    devuelve puntos es mayor que 10
fin
funcion calla
    puntos_de_aqui es 1
fin
funcion rompe
    devuelve 1 entre 0
fin
ofrece con apunta y saluda y gana
ofrece con calla y rompe
`, `
const di = (x) => escribe(typeof x + " " + x + "\n");
const falla = (f) => { try { f(); escribe("no fallo\n"); } catch (e) { escribe(e.message.split("\n")[0] + "\n"); } };
di(p.apunta(4, false)); di(p.apunta(5, true)); di(p.gana()); di(p.saluda()); di(p.calla());
di(p.apunta(2n ** 62n, false));
falla(() => p.apunta(1)); falla(() => p.apunta(1.5, false)); falla(() => p.apunta(2n ** 63n, false));
di(p.gana());
falla(() => p.rompe()); falla(() => p.gana());
di(Object.keys(p).join());
`, nil)
	esperado := `number 4
number 14
boolean true
string hola, ñu
object null
bigint 4611686018427387918
"apunta" necesita 2 datos y le das 1.
A Fal solo le llegan numeros enteros y si o no, y esto es 1.5.
A Fal solo le llegan numeros enteros y si o no, y esto es 9223372036854775808.
boolean true
No se puede dividir entre cero.
El programa ya habia reventado. Vuelve a abrirlo.
string apunta,saluda,gana,calla,rompe`
	if salida != esperado {
		t.Errorf("salio:\n%s", salida)
	}
}

func TestWebNoCompila(t *testing.T) {
	for programa, aviso := range map[string]string{
		"x es lista con 1 y 2":                   "todavia no hay listas",
		"x es 0.5":                               "solo hay numeros enteros",
		"escribe y_esto":                         `No hay nada que se llame "y_esto"`,
		"ofrece con juega":                       `ninguna funcion que se llame "juega"`,
		"si verdadero\n    ofrece con f\nfin":    "arriba del todo",
		"r es reserva con 5 y 3":                 "1, 2, 4 u 8",
		"funcion largo\nfin":                     `Ya hay una funcion "largo"`,
		"detente":                                "dentro de un bucle",
		"devuelve 3":                             "dentro de una funcion",
		"funcion f con a\nfin\nf con 1 y 2":      "necesita 1 datos y le das 2",
		"p es pregunta \"x\"":                    "la pagina",
		"funcion f\n    funcion g\n    fin\nfin": "arriba del todo",
		"funcion f\nfin\nf es 3":                 "a la vez una funcion y una variable",
		"usa \"no_esta.fal\"":                    "No pude abrir",
		"escribe lee_puerto de 96":               `ninguna funcion que se llame "lee_puerto"`,
	} {
		_, err := compilarWeb(programa, leerDe(nil))
		if err == nil || !strings.Contains(err.Mensaje, aviso) {
			t.Errorf("%s\n  esperaba %q y salio %v", programa, aviso, err)
		}
	}
}
