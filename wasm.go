package main

// El compilador para la web: convierte un programa de Fal en WebAssembly, que
// el navegador traduce a codigo maquina. El interprete tambien corre en el
// navegador, pero un ajedrez mira cientos de miles de jugadas por segundo y
// ahi no pasaba de unos miles.
//
// Compila el mismo Fal pequeño que el del nucleo y con las mismas reglas: cada
// valor lleva su etiqueta, y lo que se sale revienta diciendo la linea. Cambia
// de donde sale la memoria, que aqui se pide con "reserva".

import (
	"encoding/binary"
	"strings"
)

const (
	i32Wasm = 0x7F
	i64Wasm = 0x7E
)

const (
	wNoPasa   = 0x00
	wBloque   = 0x02
	wBucle    = 0x03
	wSi       = 0x04
	wSino     = 0x05
	wFin      = 0x0B
	wSalta    = 0x0C
	wSaltaSi  = 0x0D
	wVuelve   = 0x0F
	wLlama    = 0x10
	wTira     = 0x1A
	wLee      = 0x20
	wPon      = 0x21
	wLeeGlob  = 0x23
	wPonGlob  = 0x24
	wVacio    = 0x40
	wI32      = 0x41
	wI64      = 0x42
	wNo32     = 0x45
	wIgual32  = 0x46
	wDist32   = 0x47
	wMenorU32 = 0x49
	wNo64     = 0x50
	wIgual64  = 0x51
	wDist64   = 0x52
	wMenor    = 0x53
	wMayor    = 0x55
	wMayorU   = 0x56
	wMenorIg  = 0x57
	wMayorIg  = 0x59
	wMayorIgU = 0x5A
	wSuma32   = 0x6A
	wResta32  = 0x6B
	wY32      = 0x71
	wO32      = 0x72
	wIzq32    = 0x74
	wSuma     = 0x7C
	wResta    = 0x7D
	wPor      = 0x7E
	wEntre    = 0x7F
	wResto    = 0x81
	wY        = 0x83
	wO        = 0x84
	wOEx      = 0x85
	wIzq      = 0x86
	wDerU     = 0x88
	wGira     = 0x89
	wA32      = 0xA7
	wA64U     = 0xAD
)

// Las que ya estan cuando empieza el programa: tres que pone la pagina y dos
// escritas aqui. Detras va el programa de arriba y luego sus funciones.
const (
	fnEscribe = iota
	fnRevienta
	fnMilisegundos
	fnCabeProducto
	fnReserva
	fnPrograma
	fnPrimera
)

var integradasWeb = map[string][2]int{
	"reserva":               {1, 2},
	"largo":                 {1, 1},
	"cociente":              {2, 2},
	"milisegundos":          {0, 0},
	"ofrece":                {1, 100},
	"suma_cuadruple":        {2, 2},
	"producto_cuadruple":    {2, 2},
	"o_exclusivo_cuadruple": {2, 2},
	"gira_cuadruple":        {2, 2},
	"mitad_baja":            {1, 1},
	"mitad_alta":            {1, 1},
}

type codigoWasm struct{ b []byte }

func (w *codigoWasm) op(bytes ...byte) { w.b = append(w.b, bytes...) }

// Los numeros van en LEB128: de 7 en 7 bits, y el de arriba dice si siguen.
func (w *codigoWasm) sinSigno(n uint64) { w.b = binary.AppendUvarint(w.b, n) }

func (w *codigoWasm) conSigno(n int64) {
	for {
		trozo := byte(n & 0x7F)
		n >>= 7
		if (n == 0 && trozo&0x40 == 0) || (n == -1 && trozo&0x40 != 0) {
			w.op(trozo)
			return
		}
		w.op(trozo | 0x80)
	}
}

func (w *codigoWasm) i32(n int32) {
	w.op(wI32)
	w.conSigno(int64(n))
}

func (w *codigoWasm) i64(n int64) {
	w.op(wI64)
	w.conSigno(n)
}

func (w *codigoWasm) lee(local int32) {
	w.op(wLee)
	w.sinSigno(uint64(local))
}

func (w *codigoWasm) pon(local int32) {
	w.op(wPon)
	w.sinSigno(uint64(local))
}

func (w *codigoWasm) llama(funcion int) {
	w.op(wLlama)
	w.sinSigno(uint64(funcion))
}

func (w *codigoWasm) texto(t string) {
	w.sinSigno(uint64(len(t)))
	w.op([]byte(t)...)
}

func (w *codigoWasm) seccion(numero byte, dentro codigoWasm) {
	w.op(numero)
	w.sinSigno(uint64(len(dentro.b)))
	w.op(dentro.b...)
}

type compiladorWeb struct {
	recogida
	w         *codigoWasm
	textos    map[string]int64
	datos     []byte
	ofrecidas []*funcionNucleo
	fijas     map[string]fija

	// Lo de la funcion que se esta compilando.
	params int
	marco  []byte // el tipo de cada variable local de wasm
	hondo  int    // cuantos bloques hay abiertos
	bucles []bucleWeb
}

type bucleWeb struct{ sigue, sale int }

// fija es una global que se guarda una sola vez, antes de que corra ninguna
// funcion. De una constante se sabe el valor y de una region, lo que mide cada
// elemento, y con eso sobran casi todas las comprobaciones. El ajedrez lee el
// tablero y nombra las piezas millones de veces por segundo.
type fija struct {
	valor Valor
	ancho int32 // sinAncho si no es una region
}

const sinAncho = -1

// compilarWeb devuelve el .wasm. leer es como se llega a los archivos de "usa".
func compilarWeb(fuente string, leer func(string) (string, error)) ([]byte, *ErrorFal) {
	fuente = quitarBOM(fuente)
	programa, err := armarFuente(fuente)
	if err != nil {
		return nil, err
	}
	c := &compiladorWeb{
		recogida: nuevaRecogida("En la web", integradasWeb, func() etiqueta { return 0 }, leer),
		textos:   map[string]int64{},
		fijas:    map[string]fija{},
	}
	if err := c.recogerUsados(programa); err != nil {
		return nil, err
	}
	if err := c.recogerFunciones(programa, false, nil, "", 0); err != nil {
		return nil, err
	}
	if err := c.recogerGlobales(programa, false); err != nil {
		return nil, err
	}

	c.recogerFijas(programa)

	c.lineas = strings.Split(fuente, "\n")
	propias := c.lineas
	c.empezarFuncion(0)
	c.arriba = true
	if err := c.bloque(sinFunciones(programa)); err != nil {
		return nil, err
	}
	cuerpos := []codigoWasm{c.terminarFuncion()}

	// Crece mientras se recorre: lo que viene con "usa" entra cuando alguien
	// lo llama.
	for i := 0; i < len(c.orden); i++ {
		f := c.orden[i]
		c.lineas, c.ruta = propias, f.ruta
		if f.lineas != nil {
			c.lineas = f.lineas
		}
		cuerpo, err := c.funcion(f)
		if err != nil {
			if f.ruta != "" {
				return nil, enArchivo(err, f.ruta, f.usaEn)
			}
			return nil, err
		}
		cuerpos = append(cuerpos, cuerpo)
	}
	return c.modulo(cuerpos), nil
}

// recogerFijas mira solo el principio del programa, hasta la primera linea que
// haga algo mas que guardar un valor escrito o pedir una region.
func (c *compiladorWeb) recogerFijas(programa []Instruccion) {
	cambian, compartidas := map[string]bool{}, map[string]bool{}
	for _, f := range c.funciones {
		recogerNombres(f.cuerpo, map[string]bool{}, compartidas)
	}
	resto := sinFunciones(programa)
	for len(resto) > 0 {
		if _, es := resto[0].(*InsUsa); !es {
			g, es := resto[0].(*InsGuarda)
			if !es {
				break
			}
			n, es := g.Objetivo.(*ExNombre)
			if !es {
				break
			}
			valor, es := c.fijaDe(g.Valor)
			if !es {
				break
			}
			nombre := clave(n.Nombre)
			if _, otraVez := c.fijas[nombre]; otraVez {
				cambian[nombre] = true
			}
			c.fijas[nombre] = valor
		}
		resto = resto[1:]
	}
	recogerNombres(resto, cambian, compartidas)
	for _, nombres := range []map[string]bool{cambian, compartidas} {
		for nombre := range nombres {
			delete(c.fijas, nombre)
		}
	}
}

func (c *compiladorWeb) fijaDe(x Expresion) (fija, bool) {
	switch x := x.(type) {
	case *ExValor:
		return fija{x.V, sinAncho}, true
	case *ExBinaria:
		// "menos 5" llega como 0 menos 5.
		cero, es := x.Izq.(*ExValor)
		n, es2 := x.Der.(*ExValor)
		if es && es2 && x.Op == "menos" && cero.V == Valor(Entero(0)) {
			if v, es := n.V.(Num); es && v.rapido() {
				return fija{restaNum(Entero(0), v), sinAncho}, true
			}
		}
	case *ExLlama:
		if clave(x.Nombre) == "reserva" && len(x.Args) > 0 && c.soloCuentas(x.Args[0]) {
			ancho, err := anchoDeReserva(x.Args, x.Ln)
			return fija{nil, ancho}, err == nil
		}
	}
	return fija{}, false
}

// soloCuentas dice que x no llama a ninguna funcion del programa.
func (c *compiladorWeb) soloCuentas(x Expresion) bool {
	switch x := x.(type) {
	case *ExValor:
		return true
	case *ExNombre:
		_, es := c.fijas[clave(x.Nombre)]
		return es
	case *ExBinaria:
		return c.soloCuentas(x.Izq) && c.soloCuentas(x.Der)
	}
	return false
}

// fijaEn da lo que se sabe de x si es el nombre de una fija y no lo tapa una
// variable de la funcion.
func (c *compiladorWeb) fijaEn(x Expresion) (fija, bool) {
	n, es := x.(*ExNombre)
	if !es {
		return fija{ancho: sinAncho}, false
	}
	nombre := clave(n.Nombre)
	if _, global, hay := c.variable(nombre); !hay || global < 0 {
		return fija{ancho: sinAncho}, false
	}
	f, es := c.fijas[nombre]
	if !es {
		f.ancho = sinAncho
	}
	return f, es
}

func (c *compiladorWeb) modulo(cuerpos []codigoWasm) []byte {
	maximo := 0
	for _, f := range c.orden {
		maximo = max(maximo, len(f.params))
	}
	m := codigoWasm{b: []byte("\x00asm\x01\x00\x00\x00")}

	// El tipo n es el de una funcion de Fal con n datos: por cada uno su
	// etiqueta y su dato, y lo mismo de vuelta. Los bloques que dejan un valor
	// usan el 0.
	var tipos codigoWasm
	tipos.sinSigno(uint64(maximo + 1 + 5))
	for n := 0; n <= maximo; n++ {
		tipos.op(0x60)
		tipos.sinSigno(uint64(2 * n))
		for i := 0; i < n; i++ {
			tipos.op(i32Wasm, i64Wasm)
		}
		tipos.op(2, i32Wasm, i64Wasm)
	}
	tipos.op(0x60, 3, i32Wasm, i64Wasm, i32Wasm, 0)
	tipos.op(0x60, 4, i32Wasm, i64Wasm, i64Wasm, i64Wasm, 0)
	tipos.op(0x60, 0, 1, i64Wasm)
	tipos.op(0x60, 2, i64Wasm, i64Wasm, 1, i32Wasm)
	tipos.op(0x60, 2, i64Wasm, i32Wasm, 1, i64Wasm)
	m.seccion(1, tipos)

	var entran codigoWasm
	entran.op(3)
	for i, nombre := range []string{"escribe", "revienta", "milisegundos"} {
		entran.texto("fal")
		entran.texto(nombre)
		entran.op(0)
		entran.sinSigno(uint64(maximo + 1 + i))
	}
	m.seccion(2, entran)

	var funciones codigoWasm
	funciones.sinSigno(uint64(2 + len(cuerpos)))
	funciones.sinSigno(uint64(maximo + 1 + fnCabeProducto))
	funciones.sinSigno(uint64(maximo + 1 + fnReserva))
	funciones.op(0)
	for _, f := range c.orden {
		funciones.sinSigno(uint64(len(f.params)))
	}
	m.seccion(3, funciones)

	for len(c.datos)%8 != 0 {
		c.datos = append(c.datos, 0)
	}
	var memoria codigoWasm
	memoria.op(1, 0)
	memoria.sinSigno(uint64(len(c.datos)/65536 + 1))
	m.seccion(5, memoria)

	// La global 0 es la primera direccion libre. Detras van las del programa,
	// de dos en dos.
	var globales codigoWasm
	globales.sinSigno(uint64(1 + 2*len(c.globales)))
	globales.op(i64Wasm, 1)
	globales.i64(int64(len(c.datos)))
	globales.op(wFin)
	for range c.globales {
		globales.op(i32Wasm, 1, wI32, 0, wFin, i64Wasm, 1, wI64, 0, wFin)
	}
	m.seccion(6, globales)

	// Estos dos nombres llevan un espacio para que ninguna funcion se llame igual.
	var salen codigoWasm
	salen.sinSigno(uint64(2 + len(c.ofrecidas)))
	salen.texto(" memoria")
	salen.op(2, 0)
	salen.texto(" programa")
	salen.op(0, fnPrograma)
	for _, f := range c.ofrecidas {
		salen.texto(f.nombre)
		salen.op(0)
		salen.sinSigno(uint64(c.numeroDe(f)))
	}
	m.seccion(7, salen)

	var codigo codigoWasm
	codigo.sinSigno(uint64(2 + len(cuerpos)))
	for _, cuerpo := range append([]codigoWasm{cabeProducto(), reservaMemoria()}, cuerpos...) {
		codigo.sinSigno(uint64(len(cuerpo.b)))
		codigo.op(cuerpo.b...)
	}
	m.seccion(10, codigo)

	var datos codigoWasm
	datos.op(1, 0, wI32, 0, wFin)
	datos.texto(string(c.datos))
	m.seccion(11, datos)
	return m.b
}

// cabeProducto dice si a por b cabe en 64 bits. Solo se llama cuando alguno
// pasa de 32, porque lleva una division y multiplicar es de lo que mas se hace.
func cabeProducto() codigoWasm {
	const a, b = 0, 1
	var w codigoWasm
	w.op(0)
	w.lee(a)
	w.op(wNo64, wSi, wVacio)
	w.i32(1)
	w.op(wVuelve, wFin)
	// El numero mas pequeño entre menos 1 para el programa en seco, sin aviso.
	w.lee(a)
	w.i64(-1)
	w.op(wIgual64, wSi, wVacio)
	w.lee(b)
	w.i64(-1 << 63)
	w.op(wDist64, wVuelve, wFin)
	w.lee(a)
	w.lee(b)
	w.op(wPor)
	w.lee(a)
	w.op(wEntre)
	w.lee(b)
	w.op(wIgual64, wFin)
	return w
}

// reservaMemoria aparta n elementos de 2^ancho bytes, a cero, y devuelve la
// region: el largo en los 32 bits de arriba y, abajo, donde empieza y el ancho.
// Si no queda sitio devuelve menos 1.
func reservaMemoria() codigoWasm {
	const n, ancho, hasta, paginas = 0, 1, 2, 3
	var w codigoWasm
	w.op(2, 1, i64Wasm, 1, i32Wasm)
	noHay := func() {
		w.op(wSi, wVacio)
		w.i64(-1)
		w.op(wVuelve, wFin)
	}
	w.lee(n)
	w.i64(1<<31 - 1)
	w.op(wMayorU)
	noHay()

	w.lee(n)
	w.lee(ancho)
	w.op(wA64U, wIzq)
	w.i64(7)
	w.op(wSuma)
	w.i64(-8)
	w.op(wY, wLeeGlob, 0, wSuma)
	w.pon(hasta)
	w.lee(hasta)
	w.i64(1<<32 - 65536)
	w.op(wMayorU)
	noHay()

	w.lee(hasta)
	w.i64(65535)
	w.op(wSuma)
	w.i64(16)
	w.op(wDerU, wA32, 0x3F, 0, wResta32) // memory.size
	w.pon(paginas)
	w.lee(paginas)
	w.i32(0)
	w.op(0x4A, wSi, wVacio) // i32.gt_s
	w.lee(paginas)
	w.op(0x40, 0) // memory.grow
	w.i32(-1)
	w.op(wIgual32)
	noHay()
	w.op(wFin)

	w.lee(n)
	w.i64(32)
	w.op(wIzq, wLeeGlob, 0)
	w.i64(1)
	w.op(wDerU, wO)
	w.lee(ancho)
	w.op(wA64U, wO)
	w.lee(hasta)
	w.op(wPonGlob, 0, wFin)
	return w
}
