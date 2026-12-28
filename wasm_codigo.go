package main

// La traduccion de cada instruccion y cada expresion a WebAssembly.
//
// Una expresion deja dos valores en la pila de wasm, la etiqueta y el dato.
// Comprobar la etiqueta en cada operacion parece caro, pero el compilador del
// navegador ve de donde sale y quita casi todas las comprobaciones.

import (
	"slices"
	"strings"
)

// Las variables de paso de cada funcion. Solo se usan entre dos expresiones,
// nunca a traves de una, asi que valen las mismas para todas.
const (
	pasoA = 2 * iota // etiqueta, y en la siguiente el dato
	pasoB
	pasoC
	pasoCual // aqui la etiqueta no lo es: guarda una direccion
	dePaso
)

func (c *compiladorWeb) empezarFuncion(params int) {
	c.w = &codigoWasm{}
	c.params, c.marco, c.hondo, c.bucles = params, nil, 0, nil
	c.locales = map[string]int32{}
	c.arriba = false
	for i := 0; i < dePaso; i += 2 {
		c.pareja()
	}
}

// pareja aparta sitio para un valor: la etiqueta y, en la siguiente, el dato.
func (c *compiladorWeb) pareja() int32 {
	c.marco = append(c.marco, i32Wasm, i64Wasm)
	return int32(2*c.params + len(c.marco) - 2)
}

func (c *compiladorWeb) paso(cual int) int32 { return int32(2*c.params + cual) }

func (c *compiladorWeb) terminarFuncion() codigoWasm {
	c.nada()
	c.w.op(wFin)
	var entera codigoWasm
	entera.sinSigno(uint64(len(c.marco)))
	for _, tipo := range c.marco {
		entera.op(1, tipo)
	}
	entera.op(c.w.b...)
	return entera
}

func (c *compiladorWeb) funcion(f *funcionNucleo) (codigoWasm, *ErrorFal) {
	c.empezarFuncion(len(f.params))
	for i, p := range f.params {
		c.locales[p] = int32(2 * i)
	}
	guardados, compartidos := map[string]bool{}, map[string]bool{}
	recogerNombres(f.cuerpo, guardados, compartidos)
	for _, nombre := range ordenados(guardados) {
		if _, esParam := c.locales[nombre]; esParam || compartidos[nombre] {
			continue
		}
		if _, hay := c.funciones[nombre]; hay {
			return codigoWasm{}, nuevoError(`"`+nombre+`" ya es el nombre de una funcion.`, f.linea,
				"Usa otro nombre para la variable.", ClaseNombre)
		}
		c.locales[nombre] = c.pareja()
	}
	if err := c.bloque(f.cuerpo); err != nil {
		return codigoWasm{}, err
	}
	return c.terminarFuncion(), nil
}

func (c *compiladorWeb) numeroDe(f *funcionNucleo) int {
	c.haceFalta(f)
	return fnPrimera + slices.Index(c.orden, f)
}

// Los bloques. wasm no salta a una direccion sino "tantos bloques hacia
// fuera", asi que hay que llevar la cuenta de los abiertos.

func (c *compiladorWeb) abre(que, tipo byte) int {
	c.w.op(que, tipo)
	c.hondo++
	return c.hondo
}

func (c *compiladorWeb) cierra() {
	c.w.op(wFin)
	c.hondo--
}

func (c *compiladorWeb) salta(como byte, a int) {
	c.w.op(como)
	c.w.sinSigno(uint64(c.hondo - a))
}

func (c *compiladorWeb) nada() {
	c.w.i32(etiquetaNada)
	c.w.i64(0)
}

// texto devuelve el dato de un texto escrito en el programa. Es el mismo que
// el de una region de bytes, para que elemento y largo no los distingan. Cada
// texto se guarda una sola vez, y por eso dos iguales tienen el mismo dato.
func (c *compiladorWeb) texto(t string) int64 {
	if dato, hay := c.textos[t]; hay {
		return dato
	}
	for len(c.datos)%8 != 0 {
		c.datos = append(c.datos, 0)
	}
	dato := int64(len(t))<<32 | int64(len(c.datos)>>1)
	c.datos = append(c.datos, t...)
	c.textos[t] = dato
	return dato
}

// Los avisos

func (c *compiladorWeb) revienta(ln int, mensaje, pista string) {
	c.w.i32(etiquetaTexto)
	c.w.i64(c.texto(mensaje))
	c.revientaCon(ln, pista)
}

// revientaCon espera el mensaje ya en la pila, que en "falla" es un valor.
func (c *compiladorWeb) revientaCon(ln int, pista string) {
	c.w.i64(c.texto(c.donde(ln)))
	c.w.i64(c.texto(pista))
	c.w.llama(fnRevienta)
	c.w.op(wNoPasa)
}

func (c *compiladorWeb) siRevienta(ln int, mensaje, pista string) {
	c.abre(wSi, wVacio)
	c.revienta(ln, mensaje, pista)
	c.cierra()
}

func (c *compiladorWeb) exigePaso(cual int, etiqueta int32, ln int, mensaje, pista string) {
	c.w.lee(c.paso(cual))
	c.w.i32(etiqueta)
	c.w.op(wDist32)
	c.siRevienta(ln, mensaje, pista)
}

// exprDe compila x, comprueba su etiqueta y deja solo el dato.
func (c *compiladorWeb) exprDe(x Expresion, etiqueta int32, ln int, mensaje, pista string) *ErrorFal {
	if err := c.expr(x); err != nil {
		return err
	}
	c.guardaPaso(pasoA)
	c.exigePaso(pasoA, etiqueta, ln, mensaje, pista)
	c.w.lee(c.paso(pasoA) + 1)
	return nil
}

func (c *compiladorWeb) guardaPaso(cual int) {
	c.w.pon(c.paso(cual) + 1)
	c.w.pon(c.paso(cual))
}

func (c *compiladorWeb) noHayTodavia(que string, ln int) *ErrorFal {
	return nuevoError(c.sitio+" todavia no hay "+que+".", ln,
		"--web compila un Fal mas pequeño: numeros enteros, textos escritos en el programa, "+
			"verdadero y falso, memoria pedida con reserva y funciones.", ClaseSintaxis)
}

// Instrucciones

func (c *compiladorWeb) bloque(instrucciones []Instruccion) *ErrorFal {
	for _, ins := range instrucciones {
		if err := c.instruccion(ins); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiladorWeb) instruccion(ins Instruccion) *ErrorFal {
	w := c.w
	ln := ins.linea()
	switch x := ins.(type) {
	case *InsEscribe:
		if err := c.expr(x.Valor); err != nil {
			return err
		}
		salto := int32(0)
		if x.Salto {
			salto = 1
		}
		w.i32(salto)
		w.llama(fnEscribe)

	case *InsGuarda:
		return c.guardar(x)

	case *InsSuelta:
		if ll, es := x.Valor.(*ExLlama); es && clave(ll.Nombre) == "ofrece" && c.arriba && c.hondo == 0 {
			return c.ofrece(ll)
		}
		if err := c.expr(x.Valor); err != nil {
			return err
		}
		w.op(wTira, wTira)

	case *InsSi:
		if err := c.condicion(x.Condicion, ln); err != nil {
			return err
		}
		c.abre(wSi, wVacio)
		if err := c.bloque(x.Cuerpo); err != nil {
			return err
		}
		if len(x.Sino) > 0 {
			w.op(wSino)
			if err := c.bloque(x.Sino); err != nil {
				return err
			}
		}
		c.cierra()

	case *InsMientras:
		sale := c.abre(wBloque, wVacio)
		sigue := c.abre(wBucle, wVacio)
		if err := c.condicion(x.Condicion, ln); err != nil {
			return err
		}
		w.op(wNo32)
		c.salta(wSaltaSi, sale)
		return c.cuerpoDeBucle(x.Cuerpo, sigue, sale)

	case *InsRepite:
		if err := c.exprDe(x.Veces, etiquetaNumero, ln, `"repite" necesita un numero de veces.`, ""); err != nil {
			return err
		}
		quedan := c.pareja() + 1
		w.pon(quedan)
		sale := c.abre(wBloque, wVacio)
		sigue := c.abre(wBucle, wVacio)
		w.lee(quedan)
		w.i64(0)
		w.op(wMenorIg)
		c.salta(wSaltaSi, sale)
		w.lee(quedan)
		w.i64(1)
		w.op(wResta)
		w.pon(quedan)
		return c.cuerpoDeBucle(x.Cuerpo, sigue, sale)

	case *InsCuenta:
		return c.cuenta(x)

	case *InsRecorre:
		return c.recorre(x)

	case *InsDevuelve:
		if c.arriba {
			return nuevoError(`"devuelve" solo tiene sentido dentro de una funcion.`, ln, "", ClaseSintaxis)
		}
		if x.Valor == nil {
			c.nada()
		} else if err := c.expr(x.Valor); err != nil {
			return err
		}
		w.op(wVuelve)

	case *InsDetente, *InsContinua:
		if len(c.bucles) == 0 {
			return nuevoError("Esto solo se puede usar dentro de un bucle.", ln, "", ClaseSintaxis)
		}
		b := c.bucles[len(c.bucles)-1]
		if _, es := x.(*InsDetente); es {
			c.salta(wSalta, b.sale)
		} else {
			c.salta(wSalta, b.sigue)
		}

	case *InsFalla:
		if err := c.expr(x.Mensaje); err != nil {
			return err
		}
		c.revientaCon(ln, "")

	case *InsComparte:
		// Ya se tuvo en cuenta al repartir las variables de la funcion.

	case *InsFuncion:
		return nuevoError("Las funciones se escriben arriba del todo, no dentro de otro bloque.",
			ln, "", ClaseSintaxis)
	case *InsUsa:
		if !c.usados[x] {
			return nuevoError(`"usa" va arriba del todo, fuera de cualquier bloque.`, ln, "", ClaseSintaxis)
		}
	case *InsTipo:
		return c.noHayTodavia("tipos", ln)
	case *InsIntenta, *InsRelanza:
		return c.noHayTodavia(`"intenta"`, ln)
	case *InsAgrega, *InsQuita:
		return c.noHayTodavia("listas", ln)
	default:
		return c.noHayTodavia("esa instruccion", ln)
	}
	return nil
}

// cuerpoDeBucle cierra tambien los dos bloques que abrio quien la llama.
func (c *compiladorWeb) cuerpoDeBucle(cuerpo []Instruccion, sigue, sale int) *ErrorFal {
	c.bucles = append(c.bucles, bucleWeb{sigue, sale})
	err := c.bloque(cuerpo)
	c.bucles = c.bucles[:len(c.bucles)-1]
	c.salta(wSalta, sigue)
	c.cierra()
	c.cierra()
	return err
}

func (c *compiladorWeb) condicion(x Expresion, ln int) *ErrorFal {
	err := c.exprDe(x, etiquetaBooleano, ln, "Una condicion tiene que dar verdadero o falso.", "")
	c.w.op(wA32)
	return err
}

// cuenta sigue al interprete: la direccion sale sola de desde y hasta, el
// paso se toma sin signo, y cambiar la variable dentro no mueve la cuenta.
func (c *compiladorWeb) cuenta(x *InsCuenta) *ErrorFal {
	w := c.w
	ln := x.Ln
	va, hasta, paso := c.pareja()+1, c.pareja()+1, c.pareja()+1
	if err := c.exprDe(x.Desde, etiquetaNumero, ln, `"desde" necesita un numero.`, ""); err != nil {
		return err
	}
	w.pon(va)
	if err := c.exprDe(x.Hasta, etiquetaNumero, ln, `"hasta" necesita un numero.`, ""); err != nil {
		return err
	}
	w.pon(hasta)
	if x.Paso == nil {
		w.i64(1)
	} else if err := c.exprDe(x.Paso, etiquetaNumero, ln, "El paso de la cuenta tiene que ser un numero.", ""); err != nil {
		return err
	}
	w.pon(paso)

	cambia := func() {
		c.abre(wSi, wVacio)
		w.i64(0)
		w.lee(paso)
		w.op(wResta)
		w.pon(paso)
		c.cierra()
	}
	w.lee(paso)
	w.i64(0)
	w.op(wMenor)
	cambia()
	w.lee(paso)
	w.op(wNo64)
	c.siRevienta(ln, "El paso de la cuenta no puede ser 0.", "")
	// El numero mas pequeño no tiene opuesto y sigue siendo negativo.
	w.lee(paso)
	w.i64(0)
	w.op(wMenor)
	c.siRevienta(ln, "Ese paso es demasiado grande.", "")
	w.lee(hasta)
	w.lee(va)
	w.op(wMenor)
	cambia()

	sale := c.abre(wBloque, wVacio)
	otra := c.abre(wBucle, wVacio)
	w.lee(va)
	w.lee(hasta)
	w.op(wMayor)
	w.lee(va)
	w.lee(hasta)
	w.op(wMenor)
	w.lee(paso)
	w.i64(0)
	w.op(wMayor, 0x1B) // select
	c.salta(wSaltaSi, sale)
	sigue := c.abre(wBloque, wVacio)
	w.i32(etiquetaNumero)
	w.lee(va)
	c.guardarVariable(clave(x.Nombre))
	c.bucles = append(c.bucles, bucleWeb{sigue, sale})
	if err := c.bloque(x.Cuerpo); err != nil {
		return err
	}
	c.bucles = c.bucles[:len(c.bucles)-1]
	c.cierra()

	// Pasarse del numero mas grande solo puede pasar despues de la ultima
	// vuelta, asi que es el final de la cuenta y no un error.
	w.lee(va)
	w.pon(c.paso(pasoA) + 1)
	w.lee(paso)
	w.pon(c.paso(pasoB) + 1)
	w.lee(va)
	w.lee(paso)
	w.op(wSuma)
	w.pon(va)
	c.desborda(va, false)
	c.salta(wSaltaSi, sale)
	c.salta(wSalta, otra)
	c.cierra()
	c.cierra()
	return nil
}

// desborda dice si la suma (o la resta) de los pasos A y B que hay en r se
// salio: pasa cuando el signo de r no puede salir de los otros dos.
func (c *compiladorWeb) desborda(r int32, resta bool) {
	w := c.w
	a, b := c.paso(pasoA)+1, c.paso(pasoB)+1
	w.lee(a)
	w.lee(r)
	w.op(wOEx)
	if resta {
		w.lee(a)
	} else {
		w.lee(r)
	}
	w.lee(b)
	w.op(wOEx, wY)
	w.i64(0)
	w.op(wMenor)
}

// recorre da los bytes de un texto o los elementos de una region, uno a uno.
func (c *compiladorWeb) recorre(x *InsRecorre) *ErrorFal {
	w := c.w
	ln := x.Ln
	if err := c.expr(x.Coleccion); err != nil {
		return err
	}
	coleccion, vuelta := c.pareja(), c.pareja()+1
	w.pon(coleccion + 1)
	w.pon(coleccion)
	w.lee(coleccion)
	w.i32(etiquetaTexto)
	w.op(wMenorU32)
	c.siRevienta(ln, `"para cada ... en" recorre un texto o una region.`, c.sitio+" todavia no hay listas.")
	// Puede ser la segunda vez que pasa por aqui, dentro de otro bucle.
	w.i64(0)
	w.pon(vuelta)

	sale := c.abre(wBloque, wVacio)
	sigue := c.abre(wBucle, wVacio)
	w.lee(vuelta)
	w.lee(coleccion + 1)
	w.i64(32)
	w.op(wDerU, wMayorIgU)
	c.salta(wSaltaSi, sale)
	w.lee(coleccion + 1)
	w.pon(c.paso(pasoB) + 1)
	w.lee(vuelta)
	c.direccion(sinAncho)
	w.lee(vuelta)
	w.i64(1)
	w.op(wSuma)
	w.pon(vuelta)
	c.leeElemento(sinAncho)
	c.guardarVariable(clave(x.Nombre))
	return c.cuerpoDeBucle(x.Cuerpo, sigue, sale)
}

// Variables

func (c *compiladorWeb) cargarVariable(local int32, global int) {
	if global >= 0 {
		c.w.op(wLeeGlob)
		c.w.sinSigno(uint64(1 + 2*global))
		c.w.op(wLeeGlob)
		c.w.sinSigno(uint64(2 + 2*global))
		return
	}
	c.w.lee(local)
	c.w.lee(local + 1)
}

func (c *compiladorWeb) guardarVariable(nombre string) {
	local, global, _ := c.variable(nombre)
	if global >= 0 {
		c.w.op(wPonGlob)
		c.w.sinSigno(uint64(2 + 2*global))
		c.w.op(wPonGlob)
		c.w.sinSigno(uint64(1 + 2*global))
		return
	}
	c.w.pon(local + 1)
	c.w.pon(local)
}

func (c *compiladorWeb) guardar(x *InsGuarda) *ErrorFal {
	w := c.w
	ln := x.Ln
	if err := c.expr(x.Valor); err != nil {
		return err
	}
	switch obj := x.Objetivo.(type) {
	case *ExNombre:
		c.guardarVariable(clave(obj.Nombre))
		return nil

	case *ExElemento:
		if err := c.dosValores(obj.Coleccion, obj.Posicion, pasoB, pasoC); err != nil {
			return err
		}
		c.guardaPaso(pasoA)
		w.lee(c.paso(pasoB))
		w.i32(etiquetaTexto)
		w.op(wIgual32)
		c.siRevienta(ln, "Los textos escritos en el programa no se pueden cambiar.",
			"Para cambiar bytes, pide una region con reserva.")
		f, _ := c.fijaEn(obj.Coleccion)
		c.lugar(ln, f.ancho)
		c.exigePaso(pasoA, etiquetaNumero, ln, "En una region solo se guardan numeros.", "")
		c.ponElemento(ln, f.ancho)
		return nil
	}
	return c.noHayTodavia("objetos con campos", ln)
}

// Las regiones

// lugar comprueba la coleccion que hay en el paso B y la posicion del C, y
// deja la direccion del elemento en el paso Cual. Si ya se sabe el ancho es
// que es una region, y eso no hace falta mirarlo.
func (c *compiladorWeb) lugar(ln int, ancho int32) {
	w := c.w
	pos, n := c.paso(pasoC)+1, c.paso(pasoCual)+1
	if ancho == sinAncho {
		w.lee(c.paso(pasoB))
		w.i32(etiquetaTexto)
		w.op(wMenorU32)
		c.siRevienta(ln, "Solo se pueden sacar elementos de un texto o de una region.", "")
	}
	c.exigePaso(pasoC, etiquetaNumero, ln, "La posicion de un elemento tiene que ser un numero.", "")

	fuera := func() {
		w.lee(n)
		w.lee(c.paso(pasoB) + 1)
		w.i64(32)
		w.op(wDerU, wMayorIgU)
	}
	w.lee(pos)
	w.i64(1)
	w.op(wResta)
	w.pon(n)
	fuera()
	c.abre(wSi, wVacio)
	// Puede ser que cuente desde el final: con menos 1 se llega al ultimo.
	w.lee(pos)
	w.lee(c.paso(pasoB) + 1)
	w.i64(32)
	w.op(wDerU, wSuma)
	w.pon(n)
	w.lee(pos)
	w.i64(0)
	w.op(wMayorIg)
	fuera()
	w.op(wO32)
	c.siRevienta(ln, "No hay ningun elemento en esa posicion.",
		"Se cuenta desde el 1, y con menos 1 llegas al ultimo. Mira el largo antes.")
	c.cierra()
	w.lee(n)
	c.direccion(ancho)
}

// direccion pasa de la posicion que hay en la pila, contada desde 0, a la
// direccion de ese elemento en la region del paso B.
func (c *compiladorWeb) direccion(ancho int32) {
	w := c.w
	w.op(wA32)
	c.ancho(ancho)
	w.op(wIzq32)
	w.lee(c.paso(pasoB) + 1)
	w.op(wA32)
	w.i32(-4)
	w.op(wY32)
	w.i32(1)
	w.op(wIzq32, wSuma32)
	w.pon(c.paso(pasoCual))
}

func (c *compiladorWeb) ancho(sabido int32) {
	if sabido != sinAncho {
		c.w.i32(sabido)
		return
	}
	c.w.lee(c.paso(pasoB) + 1)
	c.w.op(wA32)
	c.w.i32(3)
	c.w.op(wY32)
}

// porAncho escribe una de estas cuatro operaciones segun lo que mida cada
// elemento.
func (c *compiladorWeb) porAncho(ancho int32, tipo byte, ops [4]byte, antes func()) {
	if ancho != sinAncho {
		antes()
		c.w.op(ops[ancho], byte(ancho), 0)
		return
	}
	for n := int32(3); n > 0; n-- {
		c.ancho(sinAncho)
		c.w.i32(n)
		c.w.op(wIgual32)
		c.abre(wSi, tipo)
		antes()
		c.w.op(ops[n], byte(n), 0)
		c.w.op(wSino)
	}
	antes()
	c.w.op(ops[0], 0, 0)
	for n := 3; n > 0; n-- {
		c.cierra()
	}
}

func (c *compiladorWeb) leeElemento(ancho int32) {
	c.w.i32(etiquetaNumero)
	c.porAncho(ancho, i64Wasm, [4]byte{0x31, 0x33, 0x35, 0x29}, func() { c.w.lee(c.paso(pasoCual)) })
}

func (c *compiladorWeb) ponElemento(ln int, ancho int32) {
	w := c.w
	valor := c.paso(pasoA) + 1
	c.ancho(ancho)
	w.i32(3)
	w.op(wDist32)
	c.abre(wSi, wVacio)
	w.lee(valor)
	w.i64(8)
	c.ancho(ancho)
	w.op(wA64U, wIzq, wDerU)
	w.i64(0)
	w.op(wDist64)
	c.siRevienta(ln, "Ese numero no cabe en un elemento de esta region.",
		"Un elemento de 1 byte guarda de 0 a 255; de 2, hasta 65535; de 4, hasta 4294967295. "+
			"Los de 8 guardan cualquier numero.")
	c.cierra()
	c.porAncho(ancho, wVacio, [4]byte{0x3C, 0x3D, 0x3E, 0x37}, func() {
		w.lee(c.paso(pasoCual))
		w.lee(valor)
	})
}

// Expresiones

func (c *compiladorWeb) expr(x Expresion) *ErrorFal {
	w := c.w
	ln := x.linea()
	switch x := x.(type) {
	case *ExValor:
		return c.constante(x.V, ln)

	case *ExNombre:
		if f, es := c.fijaEn(x); es && f.ancho == sinAncho {
			return c.constante(f.valor, ln)
		}
		nombre := clave(x.Nombre)
		if local, global, hay := c.variable(nombre); hay {
			c.cargarVariable(local, global)
			return nil
		}
		// Un nombre suelto que es una funcion se llama, como en el interprete.
		_, propia := c.funciones[nombre]
		_, deSerie := c.integradas[nombre]
		if propia || deSerie {
			return c.llamada(nombre, nil, ln)
		}
		return nuevoError(`No hay nada que se llame "`+nombre+`".`, ln,
			"Si es una variable, guardale algo antes:   "+nombre+" es 0", ClaseNombre)

	case *ExBinaria:
		if x.Op == "y" || x.Op == "o" {
			return c.logica(x)
		}
		return c.aritmetica(x.Op, x.Izq, x.Der, ln)

	case *ExCompara:
		return c.compara(x.Op, x.Izq, x.Der, ln)

	case *ExNego:
		w.i32(etiquetaBooleano)
		if err := c.exprDe(x.Valor, etiquetaBooleano, ln, `"no" necesita verdadero o falso.`, ""); err != nil {
			return err
		}
		w.op(wNo64, wA64U)
		return nil

	case *ExElemento:
		if err := c.dosValores(x.Coleccion, x.Posicion, pasoB, pasoC); err != nil {
			return err
		}
		f, _ := c.fijaEn(x.Coleccion)
		c.lugar(ln, f.ancho)
		c.leeElemento(f.ancho)
		return nil

	case *ExLlama:
		return c.llamada(clave(x.Nombre), x.Args, ln)

	case *ExDe:
		return c.llamada(clave(x.Nombre), append([]Expresion{x.Objeto}, x.Extras...), ln)

	case *ExLista:
		return c.noHayTodavia("listas", ln)
	case *ExDicc:
		return c.noHayTodavia("diccionarios", ln)
	case *ExConjunto:
		return c.noHayTodavia("conjuntos", ln)
	case *ExPregunta:
		return c.noHayTodavia(`"pregunta": los datos los da la pagina al llamar a una funcion`, ln)
	case *ExNuevo, *ExMi, *ExPadre:
		return c.noHayTodavia("tipos ni objetos", ln)
	case *ExFuncionValor:
		return c.noHayTodavia("funciones guardadas en variables", ln)
	case *ExDentro:
		return c.noHayTodavia(`"esta en"`, ln)
	}
	return c.noHayTodavia("esa expresion", ln)
}

func (c *compiladorWeb) constante(v Valor, ln int) *ErrorFal {
	w := c.w
	switch v := v.(type) {
	case Num:
		if v.esRat || v.esFlt {
			return nuevoError(c.sitio+" solo hay numeros enteros.", ln,
				"Cuenta en la unidad pequeña: centimos en vez de euros, milisegundos en vez de segundos.",
				ClaseValor)
		}
		w.i32(etiquetaNumero)
		w.i64(v.i)
	case string:
		w.i32(etiquetaTexto)
		w.i64(c.texto(v))
	case bool:
		w.i32(etiquetaBooleano)
		if v {
			w.i64(1)
		} else {
			w.i64(0)
		}
	case nil:
		c.nada()
	default:
		return c.noHayTodavia("ese tipo de valor", ln)
	}
	return nil
}

// dosValores calcula los dos antes de guardarlos, porque calcular el segundo
// usa las mismas variables de paso.
func (c *compiladorWeb) dosValores(uno, otro Expresion, enUno, enOtro int) *ErrorFal {
	if err := c.expr(uno); err != nil {
		return err
	}
	if err := c.expr(otro); err != nil {
		return err
	}
	c.guardaPaso(enOtro)
	c.guardaPaso(enUno)
	return nil
}

func (c *compiladorWeb) logica(x *ExBinaria) *ErrorFal {
	w := c.w
	mensaje := `"` + x.Op + `" une condiciones, y esto no es verdadero ni falso.`
	w.i32(etiquetaBooleano)
	if err := c.exprDe(x.Izq, etiquetaBooleano, x.Ln, mensaje, ""); err != nil {
		return err
	}
	w.op(wA32)
	c.abre(wSi, i64Wasm)
	if x.Op == "o" {
		w.i64(1)
		w.op(wSino)
	}
	if err := c.exprDe(x.Der, etiquetaBooleano, x.Ln, mensaje, ""); err != nil {
		return err
	}
	if x.Op == "y" {
		w.op(wSino)
		w.i64(0)
	}
	c.cierra()
	return nil
}

func (c *compiladorWeb) aritmetica(op string, izq, der Expresion, ln int) *ErrorFal {
	w := c.w
	if err := c.dosValores(izq, der, pasoA, pasoB); err != nil {
		return err
	}
	pista := ""
	if op == "mas" {
		pista = c.sitio + ` no se pueden unir textos. Para escribir varios seguidos, usa "sin salto".`
	}
	c.exigePaso(pasoA, etiquetaNumero, ln, `"`+op+`" necesita dos numeros, y el primero no lo es.`, pista)
	c.exigePaso(pasoB, etiquetaNumero, ln, `"`+op+`" necesita dos numeros, y el segundo no lo es.`, pista)

	a, b, r := c.paso(pasoA)+1, c.paso(pasoB)+1, c.paso(pasoC)+1
	noCabe := func() {
		c.siRevienta(ln, "El resultado no cabe en un numero de 64 bits.",
			"Van de menos 9223372036854775808 a 9223372036854775807.")
	}
	switch op {
	case "mas", "menos", "por":
		w.lee(a)
		w.lee(b)
		w.op(map[string]byte{"mas": wSuma, "menos": wResta, "por": wPor}[op])
		w.pon(r)
		if op != "por" {
			c.desborda(r, op == "menos")
			noCabe()
			break
		}
		for _, factor := range []int32{a, b} {
			w.lee(factor)
			w.i64(1 << 31)
			w.op(wSuma)
		}
		w.op(wO)
		w.i64(1<<32 - 1)
		w.op(wMayorU)
		c.abre(wSi, wVacio)
		w.lee(a)
		w.lee(b)
		w.llama(fnCabeProducto)
		w.op(wNo32)
		noCabe()
		c.cierra()

	case "entre", "cociente", "resto":
		w.lee(b)
		w.op(wNo64)
		c.siRevienta(ln, "No se puede dividir entre cero.", "")
		if op != "cociente" {
			w.lee(a)
			w.lee(b)
			w.op(wResto)
			w.pon(r)
		}
		if op == "resto" {
			break
		}
		if op == "entre" {
			w.lee(r)
			w.i64(0)
			w.op(wDist64)
			c.siRevienta(ln, "La division no da exacta, y "+strings.ToLower(c.sitio)+" no hay decimales.",
				"Usa  cociente con a y b  para la parte entera y  a resto b  para lo que sobra.")
		}
		// Sin esto wasm para el programa en seco, sin decir la linea.
		w.lee(a)
		w.i64(-1 << 63)
		w.op(wIgual64)
		w.lee(b)
		w.i64(-1)
		w.op(wIgual64, wY32)
		noCabe()
		w.lee(a)
		w.lee(b)
		w.op(wEntre)
		w.pon(r)
	default:
		return c.noHayTodavia(`"`+op+`"`, ln)
	}
	w.i32(etiquetaNumero)
	w.lee(r)
	return nil
}

func (c *compiladorWeb) compara(op string, izq, der Expresion, ln int) *ErrorFal {
	w := c.w
	if err := c.dosValores(izq, der, pasoA, pasoB); err != nil {
		return err
	}
	if op != "==" {
		mensaje := `"es ` + comoSeDice[op] + `" compara numeros, y esto no lo es.`
		c.exigePaso(pasoA, etiquetaNumero, ln, mensaje, "")
		c.exigePaso(pasoB, etiquetaNumero, ln, mensaje, "")
	}
	w.i32(etiquetaBooleano)
	w.lee(c.paso(pasoA) + 1)
	w.lee(c.paso(pasoB) + 1)
	w.op(map[string]byte{"==": wIgual64, ">": wMayor, ">=": wMayorIg, "<": wMenor, "<=": wMenorIg}[op])
	if op == "==" {
		// De tipos distintos nunca son iguales, como en el interprete.
		w.lee(c.paso(pasoA))
		w.lee(c.paso(pasoB))
		w.op(wIgual32, wY32)
	}
	w.op(wA64U)
	return nil
}

func (c *compiladorWeb) llamada(nombre string, args []Expresion, ln int) *ErrorFal {
	if cuantos, hay := c.integradas[nombre]; hay {
		if len(args) < cuantos[0] || len(args) > cuantos[1] {
			return nuevoError(`"`+nombre+`" no lleva `+itoa(len(args))+` datos.`, ln, "", ClaseValor)
		}
		return c.integrada(nombre, args, ln)
	}
	f, hay := c.funciones[nombre]
	if !hay {
		if _, _, esVariable := c.variable(nombre); esVariable {
			return nuevoError(`"`+nombre+`" es una variable, no una funcion.`, ln, "", ClaseTipo)
		}
		var nombres []string
		for n := range c.funciones {
			nombres = append(nombres, n)
		}
		for n := range c.integradas {
			nombres = append(nombres, n)
		}
		return nuevoError(`No hay ninguna funcion que se llame "`+nombre+`".`, ln,
			sugerir(nombre, nombres), ClaseNombre)
	}
	if len(args) != len(f.params) {
		return nuevoError(`"`+nombre+`" necesita `+itoa(len(f.params))+` datos y le das `+
			itoa(len(args))+`.`, ln, "", ClaseValor)
	}
	for _, a := range args {
		if err := c.expr(a); err != nil {
			return err
		}
	}
	c.w.llama(c.numeroDe(f))
	return nil
}

func (c *compiladorWeb) integrada(nombre string, args []Expresion, ln int) *ErrorFal {
	w := c.w
	switch nombre {
	case "cociente":
		return c.aritmetica("cociente", args[0], args[1], ln)

	case "largo":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		c.guardaPaso(pasoA)
		w.lee(c.paso(pasoA))
		w.i32(etiquetaTexto)
		w.op(wMenorU32)
		c.siRevienta(ln, `"largo" mide un texto o una region.`, "")
		w.i32(etiquetaNumero)
		w.lee(c.paso(pasoA) + 1)
		w.i64(32)
		w.op(wDerU)

	case "reserva":
		return c.reserva(args, ln)

	case "milisegundos":
		w.i32(etiquetaNumero)
		w.llama(fnMilisegundos)

	case "ofrece":
		return nuevoError(`"ofrece" va arriba del todo, en su propia linea.`, ln, "", ClaseSintaxis)

	case "suma_cuadruple", "producto_cuadruple", "o_exclusivo_cuadruple", "gira_cuadruple":
		if err := c.dosValores(args[0], args[1], pasoA, pasoB); err != nil {
			return err
		}
		mensaje := `"` + nombre + `" trabaja con numeros enteros.`
		c.exigePaso(pasoA, etiquetaNumero, ln, mensaje, "")
		c.exigePaso(pasoB, etiquetaNumero, ln, mensaje, "")
		if nombre == "gira_cuadruple" {
			w.lee(c.paso(pasoB) + 1)
			w.i64(63)
			w.op(wMayorU)
			c.siRevienta(ln, `"gira_cuadruple" gira de 0 a 63 bits.`, "")
		}
		w.i32(etiquetaNumero)
		w.lee(c.paso(pasoA) + 1)
		w.lee(c.paso(pasoB) + 1)
		w.op(map[string]byte{"suma_cuadruple": wSuma, "producto_cuadruple": wPor,
			"o_exclusivo_cuadruple": wOEx, "gira_cuadruple": wGira}[nombre])

	case "mitad_baja", "mitad_alta":
		w.i32(etiquetaNumero)
		if err := c.exprDe(args[0], etiquetaNumero, ln, `"`+nombre+`" parte un numero entero.`, ""); err != nil {
			return err
		}
		if nombre == "mitad_baja" {
			w.op(wA32, wA64U)
		} else {
			w.i64(32)
			w.op(wDerU)
		}
	}
	return nil
}

// anchoDeReserva da el ancho como potencia de 2: 0 para 1 byte y 3 para 8.
func anchoDeReserva(args []Expresion, ln int) (int32, *ErrorFal) {
	if len(args) < 2 {
		return 3, nil
	}
	if escrito, es := args[1].(*ExValor); es {
		n, _ := escrito.V.(Num)
		if ancho := slices.Index([]int64{1, 2, 4, 8}, n.i); ancho >= 0 {
			return int32(ancho), nil
		}
	}
	return 0, nuevoError("El ancho de una region es 1, 2, 4 u 8, escrito tal cual.", ln, "", ClaseValor)
}

func (c *compiladorWeb) reserva(args []Expresion, ln int) *ErrorFal {
	w := c.w
	ancho, err := anchoDeReserva(args, ln)
	if err != nil {
		return err
	}
	if err := c.exprDe(args[0], etiquetaNumero, ln, `"reserva" necesita saber cuantos elementos.`, ""); err != nil {
		return err
	}
	w.i32(ancho)
	w.llama(fnReserva)
	w.pon(c.paso(pasoA) + 1)
	w.lee(c.paso(pasoA) + 1)
	w.i64(0)
	w.op(wMenor)
	c.siRevienta(ln, "No hay memoria para una region asi.",
		"Tiene que caber en el navegador, y no puede llevar menos de 0 elementos.")
	w.i32(etiquetaRegion)
	w.lee(c.paso(pasoA) + 1)
	return nil
}

// ofrece apunta las funciones que la pagina podra llamar por su nombre. No
// hace nada al correr: se resuelve entero al compilar.
func (c *compiladorWeb) ofrece(x *ExLlama) *ErrorFal {
	for _, a := range x.Args {
		escrito, es := a.(*ExNombre)
		if !es {
			return nuevoError(`"ofrece" necesita nombres de funciones.`, x.Ln,
				"Por ejemplo:   ofrece con juega y deshace", ClaseSintaxis)
		}
		f, hay := c.funciones[clave(escrito.Nombre)]
		if !hay {
			return nuevoError(`No hay ninguna funcion que se llame "`+escrito.Nombre+`".`, x.Ln, "", ClaseNombre)
		}
		if !slices.Contains(c.ofrecidas, f) {
			c.haceFalta(f)
			c.ofrecidas = append(c.ofrecidas, f)
		}
	}
	return nil
}
