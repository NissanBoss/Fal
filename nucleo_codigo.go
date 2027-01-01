package main

// La traduccion de cada instruccion y cada expresion a codigo maquina.
//
// Es la forma mas sencilla que hay: cada expresion deja su valor en rax (la
// etiqueta) y rdx (el dato), y lo que hay que guardar mientras se calcula la
// otra mitad va a la pila. Sale un codigo lento al lado del de gcc, pero
// cada trozo se puede leer y comprobar por separado.

import (
	"os"
	"path"
	"strings"
)

func (c *compiladorNucleo) bloque(instrucciones []Instruccion) *ErrorFal {
	for _, ins := range instrucciones {
		if err := c.instruccion(ins); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiladorNucleo) instruccion(ins Instruccion) *ErrorFal {
	e := c.e
	ln := ins.linea()
	switch x := ins.(type) {
	case *InsEscribe:
		if err := c.expr(x.Valor); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
		salto := int64(0)
		if x.Salto {
			salto = 1
		}
		e.movImm(rdx, salto)
		e.push(rdx)
		e.movImm(rax, etiquetaBooleano)
		e.push(rax)
		e.call(c.funciones["nucleo_escribe"].entrada)
		e.addImm(rsp, 32)

	case *InsGuarda:
		return c.guardar(x)

	case *InsSuelta:
		return c.expr(x.Valor)

	case *InsSi:
		if err := c.condicion(x.Condicion, ln); err != nil {
			return err
		}
		sino, fin := e.nueva(), e.nueva()
		e.jcc(siIgual, sino)
		if err := c.bloque(x.Cuerpo); err != nil {
			return err
		}
		e.jmp(fin)
		e.aqui(sino)
		if err := c.bloque(x.Sino); err != nil {
			return err
		}
		e.aqui(fin)

	case *InsMientras:
		inicio, fin := e.nueva(), e.nueva()
		e.aqui(inicio)
		if err := c.condicion(x.Condicion, ln); err != nil {
			return err
		}
		e.jcc(siIgual, fin)
		if err := c.cuerpoDeBucle(x.Cuerpo, inicio, fin); err != nil {
			return err
		}
		e.jmp(inicio)
		e.aqui(fin)

	case *InsRepite:
		if err := c.expr(x.Veces); err != nil {
			return err
		}
		c.exige(rax, etiquetaNumero, ln, `"repite" necesita un numero de veces.`, "")
		quedan := c.hueco()
		e.guarda(rbp, quedan+8, rdx)
		inicio, fin := e.nueva(), e.nueva()
		e.aqui(inicio)
		e.lee(rdx, rbp, quedan+8)
		e.cmpImm(rdx, 0)
		e.jcc(siMenorOIgual, fin)
		e.subImm(rdx, 1)
		e.guarda(rbp, quedan+8, rdx)
		if err := c.cuerpoDeBucle(x.Cuerpo, inicio, fin); err != nil {
			return err
		}
		e.jmp(inicio)
		e.aqui(fin)

	case *InsCuenta:
		return c.cuenta(x)

	case *InsRecorre:
		return c.recorre(x)

	case *InsDevuelve:
		if c.arriba {
			return nuevoError(`"devuelve" solo tiene sentido dentro de una funcion.`, ln, "", ClaseSintaxis)
		}
		if x.Valor != nil {
			if err := c.expr(x.Valor); err != nil {
				return err
			}
		} else {
			e.movImm(rax, etiquetaNada)
			e.movImm(rdx, 0)
		}
		e.jmp(c.salida)

	case *InsDetente, *InsContinua:
		if len(c.bucles) == 0 {
			return nuevoError("Esto solo se puede usar dentro de un bucle.", ln, "", ClaseSintaxis)
		}
		b := c.bucles[len(c.bucles)-1]
		if _, es := x.(*InsDetente); es {
			e.jmp(b.sale)
		} else {
			e.jmp(b.sigue)
		}

	case *InsFalla:
		if err := c.expr(x.Mensaje); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
		for _, t := range []string{c.donde(ln), ""} {
			e.movSimbolo(rdx, c.texto(t), 0)
			e.push(rdx)
			e.movImm(rax, etiquetaTexto)
			e.push(rax)
		}
		e.call(c.funciones["nucleo_panico"].entrada)

	case *InsComparte:
		// Ya se tuvo en cuenta al repartir las variables de la funcion.

	case *InsFuncion:
		return nuevoError("Las funciones del nucleo se escriben arriba del todo, no dentro de otro bloque.",
			ln, "", ClaseSintaxis)
	case *InsTipo:
		return noHayTodavia("tipos", ln)
	case *InsIntenta, *InsRelanza:
		return noHayTodavia(`"intenta"`, ln)
	case *InsUsa:
		if u, _ := ins.(*InsUsa); !c.usados[u] {
			return nuevoError(`"usa" va arriba del todo, fuera de cualquier bloque.`, ln, "", ClaseSintaxis)
		}
	case *InsAgrega, *InsQuita:
		return noHayTodavia("listas", ln)
	default:
		return noHayTodavia("esa instruccion", ln)
	}
	return nil
}

func (c *compiladorNucleo) cuerpoDeBucle(cuerpo []Instruccion, sigue, sale etiqueta) *ErrorFal {
	c.bucles = append(c.bucles, bucleNucleo{sigue, sale})
	err := c.bloque(cuerpo)
	c.bucles = c.bucles[:len(c.bucles)-1]
	return err
}

// condicion deja las banderas listas para un "salta si es falso" (siIgual).
func (c *compiladorNucleo) condicion(x Expresion, ln int) *ErrorFal {
	if err := c.expr(x); err != nil {
		return err
	}
	c.exigeCondicion(x, ln, "Una condicion tiene que dar verdadero o falso.")
	c.e.cmpImm(rdx, 0)
	return nil
}

// cuenta sigue al interprete: la direccion sale sola de desde y hasta, el
// paso se toma sin signo, y cambiar la variable dentro no mueve la cuenta.
func (c *compiladorNucleo) cuenta(x *InsCuenta) *ErrorFal {
	e := c.e
	ln := x.Ln
	if err := c.expr(x.Desde); err != nil {
		return err
	}
	c.exige(rax, etiquetaNumero, ln, `"desde" necesita un numero.`, "")
	e.push(rdx)
	if err := c.expr(x.Hasta); err != nil {
		return err
	}
	c.exige(rax, etiquetaNumero, ln, `"hasta" necesita un numero.`, "")
	hasta := c.hueco()
	e.guarda(rbp, hasta+8, rdx)
	if x.Paso != nil {
		if err := c.expr(x.Paso); err != nil {
			return err
		}
		c.exige(rax, etiquetaNumero, ln, "El paso de la cuenta tiene que ser un numero.", "")
	} else {
		e.movImm(rdx, 1)
	}
	positivo := e.nueva()
	e.cmpImm(rdx, 0)
	e.jcc(siMayorOIgual, positivo)
	e.neg(rdx)
	e.jcc(siDesborda, c.panico(ln, "Ese paso es demasiado grande.", ""))
	e.aqui(positivo)
	e.cmpImm(rdx, 0)
	e.jcc(siIgual, c.panico(ln, "El paso de la cuenta no puede ser 0.", ""))

	e.pop(rbx)
	e.lee(rcx, rbp, hasta+8)
	adelante := e.nueva()
	e.cmp(rcx, rbx)
	e.jcc(siMayorOIgual, adelante)
	e.neg(rdx)
	e.aqui(adelante)
	paso, va := c.hueco(), c.hueco()
	e.guarda(rbp, paso+8, rdx)
	e.guarda(rbp, va+8, rbx)

	mira, atras, cuerpo, sigue, fin := e.nueva(), e.nueva(), e.nueva(), e.nueva(), e.nueva()
	e.aqui(mira)
	e.lee(rdx, rbp, va+8)
	e.lee(rcx, rbp, hasta+8)
	e.lee(rbx, rbp, paso+8)
	e.cmpImm(rbx, 0)
	e.jcc(siMenor, atras)
	e.cmp(rdx, rcx)
	e.jcc(siMayor, fin)
	e.jmp(cuerpo)
	e.aqui(atras)
	e.cmp(rdx, rcx)
	e.jcc(siMenor, fin)
	e.aqui(cuerpo)
	e.movImm(rax, etiquetaNumero)
	c.guardarVariable(clave(x.Nombre))
	if err := c.cuerpoDeBucle(x.Cuerpo, sigue, fin); err != nil {
		return err
	}
	e.aqui(sigue)
	e.lee(rdx, rbp, va+8)
	e.lee(rbx, rbp, paso+8)
	e.add(rdx, rbx)
	// Pasarse del numero mas grande solo puede pasar despues de la ultima
	// vuelta, asi que es el final de la cuenta y no un error.
	e.jcc(siDesborda, fin)
	e.guarda(rbp, va+8, rdx)
	e.jmp(mira)
	e.aqui(fin)
	return nil
}

// recorre da los bytes de un texto o los elementos de una region, uno a uno.
func (c *compiladorNucleo) recorre(x *InsRecorre) *ErrorFal {
	e := c.e
	ln := x.Ln
	if err := c.expr(x.Coleccion); err != nil {
		return err
	}
	coleccion, vuelta := c.hueco(), c.hueco()
	e.guarda(rbp, coleccion, rax)
	e.guarda(rbp, coleccion+8, rdx)
	e.call(c.rtLargo)
	c.exige(rax, etiquetaNumero, ln, `"para cada ... en" recorre un texto o una region.`,
		"En el nucleo todavia no hay listas.")
	e.movImm(rdx, 0)
	e.guarda(rbp, vuelta+8, rdx)

	inicio, fin := e.nueva(), e.nueva()
	e.aqui(inicio)
	e.lee(rax, rbp, coleccion)
	e.lee(rdx, rbp, coleccion+8)
	e.call(c.rtLargo)
	e.lee(rcx, rbp, vuelta+8)
	e.addImm(rcx, 1)
	e.cmp(rcx, rdx)
	e.jcc(siMayor, fin)
	e.guarda(rbp, vuelta+8, rcx)
	e.mov(rdx, rcx)
	e.lee(rcx, rbp, coleccion)
	e.lee(rbx, rbp, coleccion+8)
	e.movImm(rax, etiquetaNumero)
	e.call(c.rtLugar)
	e.call(c.rtLee)
	c.guardarVariable(clave(x.Nombre))
	if err := c.cuerpoDeBucle(x.Cuerpo, inicio, fin); err != nil {
		return err
	}
	e.jmp(inicio)
	e.aqui(fin)
	return nil
}

// Variables

// variable dice donde vive un nombre: en el marco (desp) o entre las
// globales (global >= 0).
func (c *recogida) variable(nombre string) (desp int32, global int, hay bool) {
	if !c.arriba {
		if d, hay := c.locales[nombre]; hay {
			return d, -1, true
		}
	}
	if g, hay := c.globales[nombre]; hay {
		return 0, g, true
	}
	return 0, -1, false
}

func (c *compiladorNucleo) cargarVariable(desp int32, global int) {
	if global >= 0 {
		c.e.movSimbolo(rbx, "globales", int64(16*global))
		c.e.lee(rax, rbx, 0)
		c.e.lee(rdx, rbx, 8)
		return
	}
	c.e.lee(rax, rbp, desp)
	c.e.lee(rdx, rbp, desp+8)
}

// guardarVariable guarda rax y rdx. El nombre siempre existe: se repartieron
// todos antes de compilar.
func (c *compiladorNucleo) guardarVariable(nombre string) {
	desp, global, _ := c.variable(nombre)
	if global >= 0 {
		c.e.movSimbolo(rbx, "globales", int64(16*global))
		c.e.guarda(rbx, 0, rax)
		c.e.guarda(rbx, 8, rdx)
		return
	}
	c.e.guarda(rbp, desp, rax)
	c.e.guarda(rbp, desp+8, rdx)
}

func (c *compiladorNucleo) guardar(x *InsGuarda) *ErrorFal {
	e := c.e
	ln := x.Ln
	switch obj := x.Objetivo.(type) {
	case *ExNombre:
		if err := c.expr(x.Valor); err != nil {
			return err
		}
		c.guardarVariable(clave(obj.Nombre))
		return nil

	case *ExElemento:
		if err := c.expr(x.Valor); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
		if err := c.expr(obj.Coleccion); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
		if err := c.expr(obj.Posicion); err != nil {
			return err
		}
		e.pop(rcx)
		e.pop(rbx)
		e.cmpImm(rcx, etiquetaTexto)
		e.jcc(siIgual, c.panico(ln, "Los textos del nucleo no se pueden cambiar.",
			"Estan escritos dentro del programa. Para cambiar bytes, usa una region."))
		e.call(c.rtLugar)
		c.siFalla(ln)
		e.pop(rax)
		e.pop(rdx)
		if !daNumero(x.Valor) {
			c.exige(rax, etiquetaNumero, ln, "En una region solo se guardan numeros.", "")
		}
		e.call(c.rtPon)
		c.siFalla(ln)
		return nil
	}
	return noHayTodavia("objetos con campos", ln)
}

// Lo que puede ir mal en las rutinas comunes. Cada una devuelve en rax la
// posicion de su aviso en esta lista, contando desde uno y en negativo.
var avisosDeRutina = [][2]string{
	{"Solo se pueden sacar elementos de un texto o de una region.", ""},
	{"La posicion de un elemento tiene que ser un numero.", ""},
	{"No hay ningun elemento en esa posicion.",
		"Se cuenta desde el 1, y con menos 1 llegas al ultimo. Mira el largo antes."},
	{"Ese numero no cabe en un elemento de esta region.",
		"Un elemento de 1 byte guarda de 0 a 255; de 2, hasta 65535; de 4, hasta 4294967295. " +
			"Los de 8 guardan cualquier numero."},
	{`Los datos de "region" tienen que ser numeros.`, ""},
	{"Cada elemento de una region ocupa 1, 2, 4 u 8 bytes.", ""},
	{"Una region tiene que tener al menos un elemento.", ""},
	// Lo que no mapean las tablas de paginas del arranque no existe todavia:
	// tocarlo seria un fallo de pagina sin nadie que lo atienda.
	{"Esa region se sale del primer giga de memoria, que es lo unico que el nucleo ve por ahora.", ""},
	{`"copia_region" cuenta con numeros.`, ""},
	{`"copia_region" copia de una region a otra.`, ""},
	{"Para copiar, las dos regiones tienen que tener el mismo ancho.", ""},
	{"Esa copia se sale de una de las dos regiones.", ""},
	{`"mezcla_blake" quiere dos regiones de 16 elementos de 8 bytes.`, ""},
}

const (
	sinElementos = -1 - iota
	posicionRara
	fueraDeSitio
	noCabeAhi
	regionSinNumeros
	anchoRaro
	regionVacia
	regionFuera
	copiaSinNumeros
	copiaSinRegiones
	copiaDeOtroAncho
	copiaFuera
	blakeSinDieciseis
)

// daNumero y daCondicion dicen que se sabe del resultado sin ejecutar nada.
// Volver a mirar la etiqueta de lo que acaba de salir de una suma no avisaba
// de nada y era una de cada tres comprobaciones.
func daNumero(x Expresion) bool {
	switch x := x.(type) {
	case *ExValor:
		_, es := x.V.(Num)
		return es
	case *ExBinaria:
		return x.Op != "y" && x.Op != "o"
	case *ExElemento:
		return true
	case *ExLlama:
		return siempreNumero[clave(x.Nombre)]
	case *ExDe:
		return siempreNumero[clave(x.Nombre)]
	}
	return false
}

func daCondicion(x Expresion) bool {
	switch x := x.(type) {
	case *ExCompara, *ExNego:
		return true
	case *ExValor:
		_, es := x.V.(bool)
		return es
	case *ExBinaria:
		return x.Op == "y" || x.Op == "o"
	}
	return false
}

var siempreNumero = map[string]bool{
	"cociente": true, "largo": true, "o_exclusivo": true, "suma_doble": true, "gira_doble": true,
	"suma_cuadruple": true, "producto_cuadruple": true, "o_exclusivo_cuadruple": true,
	"gira_cuadruple": true, "mitad_baja": true, "mitad_alta": true,
}

func (c *compiladorNucleo) exigeNumero(x Expresion, r, ln int, mensaje, pista string) {
	if !daNumero(x) {
		c.exige(r, etiquetaNumero, ln, mensaje, pista)
	}
}

func (c *compiladorNucleo) exigeCondicion(x Expresion, ln int, mensaje string) {
	if !daCondicion(x) {
		c.exige(rax, etiquetaBooleano, ln, mensaje, "")
	}
}

// Expresiones

func (c *compiladorNucleo) expr(x Expresion) *ErrorFal {
	e := c.e
	ln := x.linea()
	switch x := x.(type) {
	case *ExValor:
		return c.constante(x.V, ln)

	case *ExNombre:
		nombre := clave(x.Nombre)
		if desp, global, hay := c.variable(nombre); hay {
			c.cargarVariable(desp, global)
			return nil
		}
		// Un nombre suelto que es una funcion se llama, como en el interprete.
		if _, hay := c.funciones[nombre]; hay {
			return c.llamada(nombre, nil, ln)
		}
		if _, hay := integradasNucleo[nombre]; hay {
			return c.llamada(nombre, nil, ln)
		}
		return nuevoError(`No hay nada que se llame "`+nombre+`".`, ln,
			"Si es una variable, guardale algo antes:   "+nombre+" es 0", ClaseNombre)

	case *ExBinaria:
		switch x.Op {
		case "y", "o":
			if err := c.expr(x.Izq); err != nil {
				return err
			}
			c.exigeCondicion(x.Izq, ln, `"`+x.Op+`" une condiciones, y esto no es verdadero ni falso.`)
			fin := e.nueva()
			e.cmpImm(rdx, 0)
			if x.Op == "y" {
				e.jcc(siIgual, fin)
			} else {
				e.jcc(siDistinto, fin)
			}
			if err := c.expr(x.Der); err != nil {
				return err
			}
			c.exigeCondicion(x.Der, ln, `"`+x.Op+`" une condiciones, y esto no es verdadero ni falso.`)
			e.aqui(fin)
			return nil
		}
		return c.aritmetica(x.Op, x.Izq, x.Der, ln)

	case *ExCompara:
		return c.compara(x.Op, x.Izq, x.Der, ln)

	case *ExNego:
		if err := c.expr(x.Valor); err != nil {
			return err
		}
		c.exigeCondicion(x.Valor, ln, `"no" necesita verdadero o falso.`)
		e.xorImm(rdx, 1)
		return nil

	case *ExElemento:
		if err := c.expr(x.Coleccion); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
		if err := c.expr(x.Posicion); err != nil {
			return err
		}
		e.pop(rcx)
		e.pop(rbx)
		e.call(c.rtLugar)
		c.siFalla(ln)
		e.call(c.rtLee)
		return nil

	case *ExLlama:
		return c.llamada(clave(x.Nombre), x.Args, ln)

	case *ExDe:
		return c.llamada(clave(x.Nombre), append([]Expresion{x.Objeto}, x.Extras...), ln)

	case *ExLista:
		return noHayTodavia("listas", ln)
	case *ExDicc:
		return noHayTodavia("diccionarios", ln)
	case *ExConjunto:
		return noHayTodavia("conjuntos", ln)
	case *ExPregunta:
		return noHayTodavia(`"pregunta": el teclado lo tiene que leer el propio sistema`, ln)
	case *ExNuevo, *ExMi, *ExPadre:
		return noHayTodavia("tipos ni objetos", ln)
	case *ExFuncionValor:
		return noHayTodavia("funciones guardadas en variables", ln)
	case *ExDentro:
		return noHayTodavia(`"esta en"`, ln)
	}
	return noHayTodavia("esa expresion", ln)
}

func (c *compiladorNucleo) constante(v Valor, ln int) *ErrorFal {
	e := c.e
	switch v := v.(type) {
	case Num:
		if v.esRat || v.esFlt {
			return nuevoError("En el nucleo solo hay numeros enteros.", ln,
				"Los decimales exactos de Fal necesitan pedir memoria, y el nucleo todavia no sabe.",
				ClaseValor)
		}
		e.movImm(rax, etiquetaNumero)
		e.movImm(rdx, v.i)
	case string:
		e.movImm(rax, etiquetaTexto)
		e.movSimbolo(rdx, c.texto(v), 0)
	case bool:
		e.movImm(rax, etiquetaBooleano)
		if v {
			e.movImm(rdx, 1)
		} else {
			e.movImm(rdx, 0)
		}
	case nil:
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)
	default:
		return noHayTodavia("ese tipo de valor", ln)
	}
	return nil
}

// dosValores deja el de la izquierda en rax/rdx y el de la derecha en
// rcx/rbx.
func (c *compiladorNucleo) dosValores(izq, der Expresion) *ErrorFal {
	e := c.e
	if err := c.expr(izq); err != nil {
		return err
	}
	e.push(rdx)
	e.push(rax)
	if err := c.expr(der); err != nil {
		return err
	}
	e.mov(rcx, rax)
	e.mov(rbx, rdx)
	e.pop(rax)
	e.pop(rdx)
	return nil
}

func (c *compiladorNucleo) aritmetica(op string, izq, der Expresion, ln int) *ErrorFal {
	e := c.e
	switch op {
	case "mas", "menos", "por", "entre", "resto", "cociente":
	default:
		return noHayTodavia(`"`+op+`"`, ln)
	}
	if err := c.dosValores(izq, der); err != nil {
		return err
	}
	pista := ""
	if op == "mas" {
		pista = "En el nucleo no se pueden unir textos: no hay memoria donde dejar el resultado."
	}
	c.exigeNumero(izq, rax, ln, `"`+op+`" necesita dos numeros, y el primero no lo es.`, pista)
	c.exigeNumero(der, rcx, ln, `"`+op+`" necesita dos numeros, y el segundo no lo es.`, pista)

	desborda := c.panico(ln, "El resultado no cabe en un numero del nucleo.",
		"Los numeros del nucleo van de menos 9223372036854775808 a 9223372036854775807.")
	switch op {
	case "mas":
		e.add(rdx, rbx)
		e.jcc(siDesborda, desborda)
	case "menos":
		e.sub(rdx, rbx)
		e.jcc(siDesborda, desborda)
	case "por":
		e.imul(rdx, rbx)
		e.jcc(siDesborda, desborda)
	default:
		c.division(op, ln, desborda)
	}
	return nil
}

// division divide rdx entre rbx. El caso de menos 1 va aparte porque el
// numero mas pequeño entre menos 1 no cabe, y el procesador no avisa con un
// desborde sino con una excepcion que, sin nadie que la atienda, reinicia la
// maquina.
func (c *compiladorNucleo) division(op string, ln int, desborda etiqueta) {
	e := c.e
	e.cmpImm(rbx, 0)
	e.jcc(siIgual, c.panico(ln, "No se puede dividir entre cero.", ""))
	menosUno, fin := e.nueva(), e.nueva()
	e.cmpImm(rbx, -1)
	e.jcc(siIgual, menosUno)
	e.mov(rax, rdx)
	e.cqo()
	e.idiv(rbx) // rax el cociente, rdx el resto
	switch op {
	case "entre":
		e.cmpImm(rdx, 0)
		e.jcc(siDistinto, c.panico(ln, "La division no da exacta, y en el nucleo no hay decimales.",
			"Usa  cociente con a y b  para la parte entera y  a resto b  para lo que sobra."))
		e.mov(rdx, rax)
	case "cociente":
		e.mov(rdx, rax)
	}
	e.jmp(fin)
	e.aqui(menosUno)
	if op == "resto" {
		e.movImm(rdx, 0)
	} else {
		e.neg(rdx)
		e.jcc(siDesborda, desborda)
	}
	e.aqui(fin)
	e.movImm(rax, etiquetaNumero)
}

// bitsDoble trabaja con palabras de 32 bits sin signo, que es con lo que se
// cifra (ChaCha20 no necesita mas). Fuera de ese rango revienta en vez de
// recortar en silencio: un numero negativo aqui casi siempre es un fallo de
// quien lo llama, y cifrar con un fallo no avisa nunca.
func (c *compiladorNucleo) bitsDoble(nombre string, args []Expresion, ln int) *ErrorFal {
	e := c.e
	if err := c.dosValores(args[0], args[1]); err != nil {
		return err
	}
	mensaje := `"` + nombre + `" trabaja con numeros de 32 bits: de 0 a 4294967295.`
	c.exigeNumero(args[0], rax, ln, mensaje, "")
	c.exigeNumero(args[1], rcx, ln, mensaje, "")
	fuera := c.panico(ln, mensaje, "")
	e.movImm(rcx, 4294967295)
	for _, r := range []int{rdx, rbx} {
		e.cmpImm(r, 0)
		e.jcc(siMenor, fuera)
		e.cmp(r, rcx)
		e.jcc(siMayor, fuera)
	}
	switch nombre {
	case "o_exclusivo":
		e.xor(rdx, rbx)
	case "suma_doble":
		e.add32(rdx, rbx)
	case "gira_doble":
		e.cmpImm(rbx, 31)
		e.jcc(siMayor, c.panico(ln, `"gira_doble" gira de 0 a 31 bits.`, ""))
		e.mov(rcx, rbx)
		e.rol32(rdx)
	}
	e.movImm(rax, etiquetaNumero)
	return nil
}

// bitsCuadruple trabaja con los 64 bits enteros, que es con lo que van BLAKE2b
// y Argon2. Aqui un negativo es solo un numero con el bit de arriba puesto, y
// dar la vuelta es justo lo que se quiere, asi que no revienta por eso.
func (c *compiladorNucleo) bitsCuadruple(nombre string, args []Expresion, ln int) *ErrorFal {
	e := c.e
	if err := c.dosValores(args[0], args[1]); err != nil {
		return err
	}
	mensaje := `"` + nombre + `" trabaja con numeros enteros.`
	c.exigeNumero(args[0], rax, ln, mensaje, "")
	c.exigeNumero(args[1], rcx, ln, mensaje, "")
	switch nombre {
	case "suma_cuadruple":
		e.add(rdx, rbx)
	case "producto_cuadruple":
		e.imul(rdx, rbx)
	case "o_exclusivo_cuadruple":
		e.xor(rdx, rbx)
	case "gira_cuadruple":
		fuera := c.panico(ln, `"gira_cuadruple" gira de 0 a 63 bits.`, "")
		e.cmpImm(rbx, 0)
		e.jcc(siMenor, fuera)
		e.cmpImm(rbx, 63)
		e.jcc(siMayor, fuera)
		e.mov(rcx, rbx)
		e.rol64(rdx)
	}
	e.movImm(rax, etiquetaNumero)
	return nil
}

// miraAzar deja en rdx un 1 si el procesador sabe dar azar con RDRAND: es el
// bit 30 de ecx en la hoja 1 de cpuid. cpuid pisa rbx y rcx, que aqui no
// guardan nada entre una instruccion y otra.
func (c *compiladorNucleo) miraAzar() {
	e := c.e
	e.movImm(rax, 1)
	e.cpuid()
	e.mov(rdx, rcx)
	e.shr(rdx, 30)
	e.andImm(rdx, 1)
}

var comoSeDice = map[string]string{
	">": "mayor que", ">=": "mayor o igual que", "<": "menor que", "<=": "menor o igual que",
}

func (c *compiladorNucleo) compara(op string, izq, der Expresion, ln int) *ErrorFal {
	e := c.e
	if err := c.dosValores(izq, der); err != nil {
		return err
	}
	if op == "==" {
		e.call(c.rtIguales)
		return nil
	}
	mensaje := `"es ` + comoSeDice[op] + `" compara numeros, y esto no lo es.`
	c.exigeNumero(izq, rax, ln, mensaje, "")
	c.exigeNumero(der, rcx, ln, mensaje, "")
	// Se salta por la condicion contraria para dejar el 1 solo si se cumple.
	contraria := map[string]byte{">": siMenorOIgual, ">=": siMenor, "<": siMayorOIgual, "<=": siMayor}[op]
	fin := e.nueva()
	e.cmp(rdx, rbx)
	e.movImm(rdx, 0)
	e.jcc(contraria, fin)
	e.movImm(rdx, 1)
	e.aqui(fin)
	e.movImm(rax, etiquetaBooleano)
	return nil
}

func (c *compiladorNucleo) llamada(nombre string, args []Expresion, ln int) *ErrorFal {
	e := c.e
	if cuantos, hay := integradasNucleo[nombre]; hay {
		if strings.HasPrefix(nombre, "nucleo_") && !c.enPreludio {
			return c.nombrePermitido(nombre, ln, false)
		}
		if c.programa && soloEnElNucleo[nombre] {
			return nuevoError(`"`+nombre+`" solo tiene sentido en el nucleo, no en un programa.`, ln, "", ClaseNombre)
		}
		if len(args) < cuantos[0] || len(args) > cuantos[1] {
			pide := itoa(cuantos[0])
			if cuantos[1] != cuantos[0] {
				pide += " o " + itoa(cuantos[1])
			}
			return nuevoError(`"`+nombre+`" necesita `+pide+` datos y le das `+itoa(len(args))+`.`,
				ln, "", ClaseValor)
		}
		return c.integrada(nombre, args, ln)
	}

	f, hay := c.funciones[nombre]
	if !hay {
		if _, _, esVariable := c.variable(nombre); esVariable {
			return nuevoError(`"`+nombre+`" es una variable, no una funcion.`, ln, "", ClaseTipo)
		}
		var nombres []string
		for n, otra := range c.funciones {
			if !otra.preludio {
				nombres = append(nombres, n)
			}
		}
		for n := range integradasNucleo {
			if !strings.HasPrefix(n, "nucleo_") {
				nombres = append(nombres, n)
			}
		}
		return nuevoError(`No hay ninguna funcion que se llame "`+nombre+`".`, ln,
			sugerir(nombre, nombres), ClaseNombre)
	}
	if err := c.nombrePermitido(nombre, ln, c.enPreludio); err != nil {
		return err
	}
	if len(args) != len(f.params) {
		return nuevoError(`"`+nombre+`" necesita `+itoa(len(f.params))+` datos y le das `+
			itoa(len(args))+`.`, ln, "", ClaseValor)
	}
	for _, a := range args {
		if err := c.expr(a); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
	}
	c.haceFalta(f)
	e.call(f.entrada)
	if len(args) > 0 {
		e.addImm(rsp, int32(16*len(args)))
	}
	return nil
}

// haceFalta pone en la cola de compilar una funcion traida con "usa". Las del
// propio archivo se compilan siempre, para que un error no se esconda.
func (c *recogida) haceFalta(f *funcionNucleo) {
	if f.ruta != "" && !f.usada {
		f.usada = true
		c.orden = append(c.orden, f)
	}
}

func (c *compiladorNucleo) integrada(nombre string, args []Expresion, ln int) *ErrorFal {
	e := c.e
	switch nombre {
	case "cociente":
		return c.aritmetica("cociente", args[0], args[1], ln)

	case "largo":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		e.call(c.rtLargo)
		c.exige(rax, etiquetaNumero, ln, `"largo" mide un texto o una region.`, "")

	case "lee_puerto":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		c.puerto(rax, rdx, ln)
		e.entraPuerto()
		e.mov(rdx, rax)
		e.movImm(rax, etiquetaNumero)

	case "lee_palabra":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		c.puerto(rax, rdx, ln)
		e.entraPalabra()
		e.mov(rdx, rax)
		e.movImm(rax, etiquetaNumero)

	case "pon_en_puerto":
		if err := c.dosValores(args[0], args[1]); err != nil {
			return err
		}
		c.exige(rcx, etiquetaNumero, ln, "A un puerto solo se le mandan numeros.", "")
		e.cmpImm(rbx, 0)
		fuera := c.panico(ln, "A un puerto se le manda un byte: de 0 a 255.", "")
		e.jcc(siMenor, fuera)
		e.cmpImm(rbx, 255)
		e.jcc(siMayor, fuera)
		c.puerto(rax, rdx, ln)
		e.mov(rax, rbx)
		e.salePuerto()
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "lee_doble":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		c.puerto(rax, rdx, ln)
		e.entraDoble()
		e.mov(rdx, rax)
		e.movImm(rax, etiquetaNumero)

	case "pon_palabra", "pon_doble":
		if err := c.dosValores(args[0], args[1]); err != nil {
			return err
		}
		c.exige(rcx, etiquetaNumero, ln, "A un puerto solo se le mandan numeros.", "")
		e.cmpImm(rbx, 0)
		mensaje, tope := "A ese puerto se le mandan 16 bits: de 0 a 65535.", int64(65535)
		if nombre == "pon_doble" {
			mensaje, tope = "A ese puerto se le mandan 32 bits: de 0 a 4294967295.", 4294967295
		}
		fuera := c.panico(ln, mensaje, "")
		e.jcc(siMenor, fuera)
		e.movImm(rcx, tope)
		e.cmp(rbx, rcx)
		e.jcc(siMayor, fuera)
		c.puerto(rax, rdx, ln)
		e.mov(rax, rbx)
		if nombre == "pon_palabra" {
			e.salePalabra()
		} else {
			e.saleDoble()
		}
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "copia_region":
		return c.copiaRegion(args, ln)

	case "o_exclusivo", "suma_doble", "gira_doble":
		return c.bitsDoble(nombre, args, ln)

	case "suma_cuadruple", "producto_cuadruple", "o_exclusivo_cuadruple", "gira_cuadruple":
		return c.bitsCuadruple(nombre, args, ln)

	case "mitad_baja", "mitad_alta":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		c.exige(rax, etiquetaNumero, ln, `"`+nombre+`" parte un numero entero.`, "")
		if nombre == "mitad_baja" {
			e.mov32(rdx, rdx)
		} else {
			e.shr(rdx, 32)
		}
		e.movImm(rax, etiquetaNumero)

	case "hay_azar":
		c.miraAzar()
		e.movImm(rax, etiquetaBooleano)

	case "azar_del_procesador":
		c.miraAzar()
		e.cmpImm(rdx, 0)
		e.jcc(siIgual, c.panico(ln, "Este procesador no tiene generador de azar.",
			"Pregunta antes con hay_azar. En QEMU lo trae -cpu max."))
		e.movImm(rcx, 10)
		otra, listo := e.nueva(), e.nueva()
		e.aqui(otra)
		e.rdrand(rdx)
		e.jcc(siDebajo, listo)
		e.subImm(rcx, 1)
		e.jcc(siDistinto, otra)
		e.jmp(c.panico(ln, "El generador de azar del procesador no ha contestado en diez intentos.", ""))
		e.aqui(listo)
		e.movImm(rax, etiquetaNumero)

	case "congela":
		// En las pruebas, que el preludio congele es que algo revento.
		codigo := int64(0)
		if c.enPreludio {
			codigo = 1
		}
		emitirCongela(e, c.prueba, codigo)

	case "nucleo_etiqueta":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		e.mov(rdx, rax)
		e.andImm(rdx, 0xFF)
		e.movImm(rax, etiquetaNumero)

	case "region":
		return c.region(args, ln)

	case "atiende_interrupcion":
		return c.atiende(args, ln)

	case "activa_interrupciones":
		e.bytes(0xFB) // sti
	case "desactiva_interrupciones":
		e.bytes(0xFA) // cli
	case "espera_interrupcion":
		// sti y hlt juntos: sti no deja entrar ninguna interrupcion hasta
		// despues de la instruccion siguiente. Asi la que llegue justo aqui
		// despierta al hlt en vez de colarse antes y dejarlo dormido sin
		// nadie que lo despierte.
		e.bytes(0xFB, 0xF4)
	case "borra_el_nucleo_y_sal":
		return c.borraElNucleo(args, ln)
	case "vacia_caches":
		// wbinvd: lo que el procesador tiene en sus caches baja a la memoria.
		// Hace falta para los aparatos que leen la memoria sin mirar las
		// caches, como el IOMMU de muchos portatiles cuando busca en sus
		// tablas.
		e.bytes(0x0F, 0x09)
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "datos_de_arranque":
		e.movSimbolo(rdx, "datos_arranque", 0)
		e.lee(rdx, rdx, 0)
		e.movImm(rax, etiquetaNumero)
	case "final_del_nucleo":
		e.movSimbolo(rdx, "fin_nucleo", 0)
		e.movImm(rax, etiquetaNumero)
	case "mapa_de_puertos":
		e.movSimbolo(rdx, "tss", tamanoTSS)
		e.movImm(rax, etiquetaNumero)
	case "inicio_del_codigo":
		e.movSimbolo(rdx, "cabecera", 0)
		e.movImm(rax, etiquetaNumero)
	case "final_del_codigo":
		// Hasta donde empieza lo que va a cero: codigo, textos y la GDT.
		// Nada de eso se escribe mientras el programa corre.
		e.movSimbolo(rdx, "inicio_bss", 0)
		e.movImm(rax, etiquetaNumero)
	case "hay_no_ejecutar":
		e.movSimbolo(rdx, "hay_nx", 0)
		e.lee(rdx, rdx, 0)
		e.movImm(rax, etiquetaBooleano)

	case "usa_tablas":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		c.exige(rax, etiquetaNumero, ln, `"usa_tablas" necesita la direccion de la tabla de arriba del todo.`, "")
		mal := c.panico(ln, "Las tablas de paginas empiezan en un multiplo de 4096, dentro del primer giga.", "")
		e.mov(rcx, rdx)
		e.andImm(rcx, 4095)
		e.cmpImm(rcx, 0)
		e.jcc(siDistinto, mal)
		e.cmpImm(rdx, 0)
		e.jcc(siMenor, mal)
		e.cmpImm(rdx, memoriaVisible)
		e.jcc(siMayorOIgual, mal)
		e.bytes(0x0F, 0x22, 0xDA) // mov cr3, rdx
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "tablas_al_entrar", "tablas_al_volver":
		if err := c.expr(args[0]); err != nil {
			return err
		}
		c.exige(rax, etiquetaNumero, ln, `"`+nombre+`" necesita la direccion de la tabla de arriba del todo, o 0.`, "")
		mal := c.panico(ln, "Las tablas de paginas empiezan en un multiplo de 4096, dentro del primer giga.", "")
		e.mov(rcx, rdx)
		e.andImm(rcx, 4095)
		e.cmpImm(rcx, 0)
		e.jcc(siDistinto, mal)
		e.cmpImm(rdx, 0)
		e.jcc(siMenor, mal)
		e.cmpImm(rdx, memoriaVisible)
		e.jcc(siMayorOIgual, mal)
		if nombre == "tablas_al_entrar" {
			e.guardaAbs("cr3_entrar", rdx)
		} else {
			e.guardaAbs("cr3_volver", rdx)
		}
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "inicio_de_la_entrada":
		e.movSimbolo(rdx, "entrada_inicio", 0)
		e.movImm(rax, etiquetaNumero)
	case "final_de_la_entrada":
		e.movSimbolo(rdx, "entrada_fin", 0)
		e.movImm(rax, etiquetaNumero)
	case "inicio_de_los_descriptores":
		e.movSimbolo(rdx, "descriptores_inicio", 0)
		e.movImm(rax, etiquetaNumero)
	case "final_de_los_descriptores":
		e.movSimbolo(rdx, "descriptores_fin", 0)
		e.movImm(rax, etiquetaNumero)

	case "contexto":
		e.leeAbs(rdx, "contexto")
		e.movImm(rax, etiquetaNumero)

	case "pon_contexto":
		if err := c.direccionDeMarco(args[0], `"pon_contexto" necesita la direccion de un contexto.`, ln); err != nil {
			return err
		}
		e.guardaAbs("contexto", rdx)
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "pila_de_entrada":
		if err := c.direccionDeMarco(args[0], `"pila_de_entrada" necesita la direccion del tope de una pila.`, ln); err != nil {
			return err
		}
		e.movSimbolo(rcx, "tss", 0)
		e.guarda(rcx, 4, rdx)
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "atiende_llamadas":
		nombre, err := c.funcionQueAtiende(args[0], "atiende_llamadas", 0, ln)
		if err != nil {
			return err
		}
		c.atenciones[nombre] = true
		e.bytes(0x9C, 0xFA) // pushfq; cli
		e.movSimbolo(rsi, "idt", vectorLlamadas*16)
		e.movSimbolo(rax, "atencion:"+nombre, 0)
		emitirPuerta(e, puertaUsuario)
		e.bytes(0x9D) // popfq
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "atiende_fallos":
		nombre, err := c.funcionQueAtiende(args[0], "atiende_fallos", 3, ln)
		if err != nil {
			return err
		}
		c.fallos[nombre] = true
		e.movSimbolo(rax, "fallo:"+nombre, 0)
		e.guardaAbs("manejador_fallos", rax)
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)

	case "llama_al_sistema":
		for _, a := range args {
			if err := c.expr(a); err != nil {
				return err
			}
			c.exige(rax, etiquetaNumero, ln, `Los datos de "llama_al_sistema" tienen que ser numeros.`, "")
			e.push(rdx)
		}
		for i := len(args); i < 3; i++ {
			e.movImm(rdx, 0)
			e.push(rdx)
		}
		e.pop(rsi)
		e.pop(rdi)
		e.pop(rax)
		e.bytes(0xCD, vectorLlamadas)
		e.mov(rdx, rax)
		e.movImm(rax, etiquetaNumero)

	case "mezcla_blake":
		return c.mezclaBlake(args, ln)

	case "incluye_programa":
		return c.incluyePrograma(args[0], ln)

	case "incluye_archivo":
		return c.incluyeArchivo(args[0], ln)

	case "huella_de_programa":
		return c.huellaDePrograma(args[0], ln)
	}
	if strings.HasSuffix(nombre, "interrupciones") || nombre == "espera_interrupcion" {
		e.movImm(rax, etiquetaNada)
		e.movImm(rdx, 0)
	}
	return nil
}

// atiende pone una funcion del programa a atender una interrupcion. La
// funcion se dice por su nombre y se resuelve al compilar: en el nucleo no
// hay funciones guardadas en variables, pero el numero de la interrupcion
// si puede salir de una cuenta.
func (c *compiladorNucleo) atiende(args []Expresion, ln int) *ErrorFal {
	e := c.e
	nombre := ""
	if n, es := args[1].(*ExNombre); es {
		nombre = clave(n.Nombre)
	}
	f, hay := c.funciones[nombre]
	if !hay || (f.preludio && !c.enPreludio) {
		return nuevoError(`"atiende_interrupcion" necesita el nombre de una funcion tuya.`, ln,
			"Por ejemplo:   atiende_interrupcion con 33 y teclado", ClaseValor)
	}
	if len(f.params) > 0 {
		return nuevoError(`"`+nombre+`" no puede atender una interrupcion porque pide datos.`, ln,
			"Una interrupcion llega sin datos. Lo que necesite, que lo lea de una global o de un puerto.",
			ClaseValor)
	}
	c.haceFalta(f)
	c.atenciones[nombre] = true

	if err := c.expr(args[0]); err != nil {
		return err
	}
	c.exige(rax, etiquetaNumero, ln, "El numero de una interrupcion tiene que ser un numero.", "")
	// Las 32 primeras son las excepciones del procesador. Algunas meten un
	// codigo de error en la pila y otras no, y una funcion que no lo espera
	// volveria a una direccion equivocada.
	e.cmpImm(rdx, 32)
	e.jcc(siMenor, c.panico(ln, "Las interrupciones de la 0 a la 31 son las excepciones del procesador.",
		"Remapea el controlador de interrupciones para que las de los aparatos lleguen de la 32 en adelante."))
	e.cmpImm(rdx, 255)
	e.jcc(siMayor, c.panico(ln, "Solo hay 256 interrupciones, de la 0 a la 255.", ""))

	// La entrada de la tabla son dos palabras. Si llegase esa misma
	// interrupcion entre una y otra, saltaria a media direccion.
	e.bytes(0x9C, 0xFA) // pushfq; cli
	e.mov(rbx, rdx)
	e.shl(rbx, 4)
	e.movSimbolo(rsi, "idt", 0)
	e.add(rsi, rbx)
	e.movSimbolo(rax, "atencion:"+nombre, 0)
	emitirPuerta(e, puertaNucleo)
	e.bytes(0x9D) // popfq
	e.movImm(rax, etiquetaNada)
	e.movImm(rdx, 0)
	return nil
}

// funcionQueAtiende comprueba que lo que se pone a atender algo sea una
// funcion del programa con los datos que se le van a dar, y devuelve su nombre.
func (c *compiladorNucleo) funcionQueAtiende(arg Expresion, integrada string, datos, ln int) (string, *ErrorFal) {
	nombre := ""
	if n, es := arg.(*ExNombre); es {
		nombre = clave(n.Nombre)
	}
	f, hay := c.funciones[nombre]
	if !hay || (f.preludio && !c.enPreludio) {
		return "", nuevoError(`"`+integrada+`" necesita el nombre de una funcion tuya.`, ln, "", ClaseValor)
	}
	if len(f.params) != datos {
		return "", nuevoError(`"`+nombre+`" tiene que pedir `+itoa(datos)+` datos para "`+integrada+`".`, ln, "", ClaseValor)
	}
	c.haceFalta(f)
	return nombre, nil
}

// direccionDeMarco deja en rdx una direccion alineada del primer giga. Lo que
// se le da al procesador para cambiar de pila no se puede comprobar despues:
// mal puesto, el reinicio es mudo.
func (c *compiladorNucleo) direccionDeMarco(arg Expresion, mensaje string, ln int) *ErrorFal {
	e := c.e
	if err := c.expr(arg); err != nil {
		return err
	}
	c.exige(rax, etiquetaNumero, ln, mensaje, "")
	mal := c.panico(ln, mensaje, "Tiene que ser un multiplo de 8, dentro del primer giga.")
	e.mov(rcx, rdx)
	e.andImm(rcx, 7)
	e.cmpImm(rcx, 0)
	e.jcc(siDistinto, mal)
	e.cmpImm(rdx, 4096)
	e.jcc(siMenor, mal)
	e.cmpImm(rdx, memoriaVisible)
	e.jcc(siMayor, mal)
	return nil
}

// incluyePrograma compila otro archivo como programa suelto y lo mete en la
// imagen del sistema, que todavia no tiene disco de donde sacarlo. Devuelve
// una region con el programa entero, en palabras de 8 bytes.
func (c *compiladorNucleo) incluyePrograma(arg Expresion, ln int) *ErrorFal {
	literal, es := arg.(*ExValor)
	ruta := ""
	if es {
		ruta, es = literal.V.(string)
	}
	if !es {
		return nuevoError(`"incluye_programa" necesita la ruta escrita entre comillas.`, ln,
			"Se compila junto con el sistema, asi que no puede salir de una cuenta.", ClaseValor)
	}
	numero, hay := c.incluidos[ruta]
	if !hay {
		if c.leer == nil {
			return nuevoError(`Aqui no hay archivos que leer para "incluye_programa".`, ln, "", ClaseValor)
		}
		fuente, e := c.leer(ruta)
		if e != nil {
			return nuevoError(`No pude abrir el programa "`+ruta+`".`, ln,
				"La ruta se cuenta desde la carpeta del sistema.", ClaseValor)
		}
		avisarChoques(os.Stderr, ruta, quitarBOM(fuente))
		imagen, err := compilarImagen(fuente, opcionesNucleo{programa: true, leer: c.leer})
		if err != nil {
			err.Mensaje = ruta + ", linea " + itoa(err.Linea) + ": " + err.Mensaje
			err.Linea = ln
			return err
		}
		for len(imagen)%8 != 0 {
			imagen = append(imagen, 0)
		}
		numero = len(c.imagenes)
		c.incluidos[ruta] = numero
		c.imagenes = append(c.imagenes, imagen)
	}
	c.e.movImm(rax, int64(len(c.imagenes[numero])/8)<<16|8<<8|etiquetaRegion)
	c.e.movSimbolo(rdx, "programa:"+itoa(numero), 0)
	return nil
}

// incluyeArchivo mete un archivo tal cual en la imagen y da una region de bytes
// con el. Un programa no puede pedir archivos cuando corre, asi que lo que ya
// sabe al nacer, como su letra, le llega por aqui. Va con el codigo y es de
// solo lectura.
func (c *compiladorNucleo) incluyeArchivo(arg Expresion, ln int) *ErrorFal {
	literal, es := arg.(*ExValor)
	ruta := ""
	if es {
		ruta, es = literal.V.(string)
	}
	if !es {
		return nuevoError(`"incluye_archivo" necesita la ruta escrita entre comillas.`, ln,
			"Se mete en la imagen al compilar, asi que no puede salir de una cuenta.", ClaseValor)
	}
	if c.leer == nil {
		return nuevoError(`Aqui no hay archivos que leer para "incluye_archivo".`, ln, "", ClaseValor)
	}
	contenido, e := c.leer(ruta)
	if e != nil {
		return nuevoError(`No pude abrir el archivo "`+ruta+`".`, ln,
			"La ruta se cuenta desde la carpeta del sistema.", ClaseValor)
	}
	if len(contenido) == 0 {
		return nuevoError(`El archivo "`+ruta+`" esta vacio.`, ln,
			"Una region tiene que tener al menos un elemento.", ClaseValor)
	}
	numero, hay := c.incluidos["archivo:"+ruta]
	if !hay {
		numero = len(c.imagenes)
		c.incluidos["archivo:"+ruta] = numero
		c.imagenes = append(c.imagenes, []byte(contenido))
	}
	c.e.movImm(rax, int64(len(contenido))<<16|1<<8|etiquetaRegion)
	c.e.movSimbolo(rdx, "programa:"+itoa(numero), 0)
	return nil
}

// huellaDePrograma compila un programa como haria compila_programa y deja en la
// imagen solo los 32 bytes de su BLAKE2b. El nucleo carga los programas de un
// disco que cualquiera puede haber tocado, y con esto sabe si siguen siendo los
// suyos sin tener que llevarlos dentro. Las rutas de lo que use el programa se
// cuentan desde su carpeta, no desde la del nucleo: si no, saldria otra imagen.
func (c *compiladorNucleo) huellaDePrograma(arg Expresion, ln int) *ErrorFal {
	literal, es := arg.(*ExValor)
	ruta := ""
	if es {
		ruta, es = literal.V.(string)
	}
	if !es {
		return nuevoError(`"huella_de_programa" necesita la ruta escrita entre comillas.`, ln,
			"Se calcula al compilar el sistema, asi que no puede salir de una cuenta.", ClaseValor)
	}
	numero, hay := c.incluidos["huella:"+ruta]
	if !hay {
		if c.leer == nil {
			return nuevoError(`Aqui no hay archivos que leer para "huella_de_programa".`, ln, "", ClaseValor)
		}
		fuente, e := c.leer(ruta)
		if e != nil {
			return nuevoError(`No pude abrir el programa "`+ruta+`".`, ln,
				"La ruta se cuenta desde la carpeta del sistema.", ClaseValor)
		}
		carpeta := path.Dir(ruta)
		imagen, err := compilarImagen(quitarBOM(fuente), opcionesNucleo{programa: true,
			leer: func(incluida string) (string, error) { return c.leer(path.Join(carpeta, incluida)) }})
		if err != nil {
			err.Mensaje = ruta + ", linea " + itoa(err.Linea) + ": " + err.Mensaje
			err.Linea = ln
			return err
		}
		huella := blake2b256(imagen)
		numero = len(c.imagenes)
		c.incluidos["huella:"+ruta] = numero
		c.imagenes = append(c.imagenes, huella[:])
	}
	c.e.movImm(rax, 32<<16|1<<8|etiquetaRegion)
	c.e.movSimbolo(rdx, "programa:"+itoa(numero), 0)
	return nil
}

// copiaRegion copia n elementos de una region a otra de golpe, con las mismas
// comprobaciones que un "elemento": subir una pantalla entera de uno en uno se
// ve bajar la imagen a saltos. Se puede pisar a si misma: si el destino va
// detras del origen, se copia de atras adelante.
func (c *compiladorNucleo) copiaRegion(args []Expresion, ln int) *ErrorFal {
	e := c.e
	for _, a := range args {
		if err := c.expr(a); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
	}
	e.call(c.rtCopia)
	e.addImm(rsp, 80)
	c.siFalla(ln)
	return nil
}

// mezclaBlake da las doce rondas de BLAKE2b a una region de 16 palabras de 8
// bytes con las 16 de un bloque. Escrita en Fal, comprobar un programa de 900
// KB antes de lanzarlo tardaba dos segundos en QEMU; asi, una decima.
func (c *compiladorNucleo) mezclaBlake(args []Expresion, ln int) *ErrorFal {
	e := c.e
	for _, a := range args {
		if err := c.expr(a); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
	}
	c.usaBlake = true
	e.call(c.rtBlake)
	e.addImm(rsp, 32)
	c.siFalla(ln)
	return nil
}

// emitirBlake deja las rondas desenrolladas: en cada vuelta las cuatro
// palabras que se mezclan pasan por rax, rbx, rcx y rdx, y el resto espera en
// la region, que no hay registros para las dieciseis.
func (c *compiladorNucleo) emitirBlake() {
	e := c.e
	const mensaje, estado = 8, 24
	mal := e.nueva()
	e.aqui(c.rtBlake)
	e.mov(rbx, rsp)
	for _, sitio := range []int32{mensaje, estado} {
		e.lee(rax, rbx, sitio)
		e.movImm(rcx, 16<<16|8<<8|etiquetaRegion)
		e.cmp(rax, rcx)
		e.jcc(siDistinto, mal)
	}
	e.lee(rdi, rbx, mensaje+8)
	e.lee(rsi, rbx, estado+8)
	gira := func(r int, n byte) { e.bytes(0x48, 0xC1, 0xC8|byte(r), n) } // ror r64, n
	suma := func(r int, palabra byte) {                                  // add r64, [rdi+palabra*8]
		e.bytes(0x48, 0x03)
		e.memoria(r, rdi, int32(palabra)*8)
	}
	mezcla := func(a, b, c, d int32, x, y byte) {
		e.lee(rax, rsi, a*8)
		e.lee(rbx, rsi, b*8)
		e.lee(rcx, rsi, c*8)
		e.lee(rdx, rsi, d*8)
		e.add(rax, rbx)
		suma(rax, x)
		e.xor(rdx, rax)
		gira(rdx, 32)
		e.add(rcx, rdx)
		e.xor(rbx, rcx)
		gira(rbx, 24)
		e.add(rax, rbx)
		suma(rax, y)
		e.xor(rdx, rax)
		gira(rdx, 16)
		e.add(rcx, rdx)
		e.xor(rbx, rcx)
		gira(rbx, 63)
		e.guarda(rsi, a*8, rax)
		e.guarda(rsi, b*8, rbx)
		e.guarda(rsi, c*8, rcx)
		e.guarda(rsi, d*8, rdx)
	}
	for ronda := range 12 {
		s := &sigmaBlake[ronda%10]
		for i := range int32(4) {
			mezcla(i, 4+i, 8+i, 12+i, s[2*i], s[2*i+1])
		}
		for i := range int32(4) {
			mezcla(i, 4+(i+1)%4, 8+(i+2)%4, 12+(i+3)%4, s[8+2*i], s[9+2*i])
		}
	}
	e.movImm(rax, etiquetaNada)
	e.movImm(rdx, 0)
	e.ret()
	c.vuelveCon(mal, blakeSinDieciseis)
}

func (c *compiladorNucleo) puerto(etiq, dato, ln int) {
	c.exige(etiq, etiquetaNumero, ln, "El numero de puerto tiene que ser un numero.", "")
	fuera := c.panico(ln, "Los puertos van del 0 al 65535.", "")
	c.e.cmpImm(dato, 0)
	c.e.jcc(siMenor, fuera)
	c.e.cmpImm(dato, 65535)
	c.e.jcc(siMayor, fuera)
}

// region crea una ventana a la memoria: desde donde empieza, cuantos
// elementos tiene y cuantos bytes ocupa cada uno. Todo cabe en el propio
// valor, sin tabla aparte: la etiqueta lleva el ancho en el byte 1 y los
// elementos del bit 16 en adelante, y el dato es la direccion.
func (c *compiladorNucleo) region(args []Expresion, ln int) *ErrorFal {
	e := c.e
	for _, a := range args {
		if err := c.expr(a); err != nil {
			return err
		}
		e.push(rdx)
		e.push(rax)
	}
	if len(args) == 2 {
		e.movImm(rdx, 1)
		e.push(rdx)
		e.movImm(rax, etiquetaNumero)
		e.push(rax)
	}
	e.call(c.rtRegion)
	e.addImm(rsp, 48)
	c.siFalla(ln)
	return nil
}

// donde arma la parte del aviso que cuenta en que linea fue.
func (c *recogida) donde(linea int) string {
	donde := "linea " + itoa(linea)
	if c.enPreludio {
		donde += " del preludio"
	}
	if c.ruta != "" {
		donde += " de " + c.ruta
	}
	if linea >= 1 && linea <= len(c.lineas) {
		donde += " |  " + strings.TrimSpace(c.lineas[linea-1])
	}
	return donde
}

// Rutinas que comparte todo el programa. Devuelven en rax si salio bien, y
// quien las llama decide el mensaje, que necesita su numero de linea.
func (c *compiladorNucleo) emitirRutinas() {
	e := c.e

	e.aqui(c.pilaRota)
	// Con la pila agotada ni siquiera se puede llamar al aviso, asi que se
	// empieza una nueva: de esta ya no se vuelve.
	e.movSimbolo(rsp, "pila_tope", 0)
	e.movSimbolo(rax, "pila_suelo", 0)
	e.guardaAbs("suelo", rax)
	c.llamarPanico("Demasiadas llamadas, una dentro de otra: se acabo la pila.", "",
		"una funcion que se llama a si misma necesita un caso en el que deja de hacerlo.")

	if !c.programa {
		// Todo lo que corre antes de cambiar a las tablas del nucleo, o despues
		// de volver a las de un programa, va junto y en sus propias paginas: es
		// lo unico del nucleo que un sistema necesita poner en las tablas de
		// sus programas (ver tablas_al_entrar).
		e.alinea(4096)
		e.marca("entrada_inicio")
		c.emitirTrampas()
		for _, n := range ordenados(c.atenciones) {
			e.marca("atencion:" + n)
			c.entraEnLasTablasDelNucleo(8)
			c.entrarEnAtencion()
			e.call(c.funciones[n].entrada)
			c.salirDeAtencion()
		}
		for _, n := range ordenados(c.fallos) {
			e.marca("fallo:" + n)
			c.entrarEnAtencion()
			e.leeAbs(rdx, "fallo_numero")
			e.leeAbs(rcx, "fallo_codigo")
			e.bytes(0x0F, 0x20, 0xD3) // mov rbx, cr2
			for _, r := range []int{rdx, rcx, rbx} {
				e.push(r)
				e.movImm(rax, etiquetaNumero)
				e.push(rax)
			}
			e.call(c.funciones[n].entrada)
			c.salirDeAtencion()
		}
		emitirGDT(e)
		e.alinea(4096)
		e.marca("entrada_fin")
	}

	// rtLugar: coleccion en rcx/rbx y posicion en rax/rdx. Deja en rsi la
	// direccion y en rdi el ancho.
	malIndice, fuera, texto, region, comun, positivo := e.nueva(), e.nueva(), e.nueva(), e.nueva(), e.nueva(), e.nueva()
	e.aqui(c.rtLugar)
	e.cmpImm(rax, etiquetaNumero)
	e.jcc(siDistinto, malIndice)
	e.cmpImm(rcx, etiquetaTexto)
	e.jcc(siIgual, texto)
	e.mov(rax, rcx)
	e.andImm(rax, 0xFF)
	e.cmpImm(rax, etiquetaRegion)
	e.jcc(siIgual, region)
	e.movImm(rax, sinElementos)
	e.ret()
	e.aqui(texto)
	e.lee(rcx, rbx, 0)
	e.mov(rsi, rbx)
	e.addImm(rsi, 8)
	e.movImm(rdi, 1)
	e.jmp(comun)
	e.aqui(region)
	e.mov(rsi, rbx)
	e.mov(rdi, rcx)
	e.shr(rdi, 8)
	e.andImm(rdi, 0xFF)
	e.shr(rcx, 16)
	e.aqui(comun)
	e.cmpImm(rdx, 0)
	e.jcc(siMayorOIgual, positivo)
	e.add(rdx, rcx)
	e.addImm(rdx, 1)
	e.aqui(positivo)
	e.cmpImm(rdx, 1)
	e.jcc(siMenor, fuera)
	e.cmp(rdx, rcx)
	e.jcc(siMayor, fuera)
	e.subImm(rdx, 1)
	e.imul(rdx, rdi)
	e.add(rsi, rdx)
	e.movImm(rax, 0)
	e.ret()
	e.aqui(malIndice)
	e.movImm(rax, posicionRara)
	e.ret()
	e.aqui(fuera)
	e.movImm(rax, fueraDeSitio)
	e.ret()

	// rtLee: lee lo que hay en rsi con el ancho de rdi y lo deja en rax/rdx.
	e.aqui(c.rtLee)
	listo := e.nueva()
	anchos := []int{1, 2, 4}
	saltos := []etiqueta{e.nueva(), e.nueva(), e.nueva()}
	for i, a := range anchos {
		e.cmpImm(rdi, int32(a))
		e.jcc(siIgual, saltos[i])
	}
	e.leeAncho(8)
	e.jmp(listo)
	for i, a := range anchos {
		e.aqui(saltos[i])
		e.leeAncho(a)
		e.jmp(listo)
	}
	e.aqui(listo)
	e.mov(rdx, rax)
	e.movImm(rax, etiquetaNumero)
	e.ret()

	// rtPon: guarda rdx en rsi con el ancho de rdi.
	// Recortar en silencio un 300 a un byte es de los fallos que mas cuesta
	// encontrar, asi que no se recorta: se avisa.
	e.aqui(c.rtPon)
	ocho, noCabe, mira, hecho := e.nueva(), e.nueva(), e.nueva(), e.nueva()
	uno, dos := e.nueva(), e.nueva()
	e.cmpImm(rdi, 8)
	e.jcc(siIgual, ocho)
	e.cmpImm(rdx, 0)
	e.jcc(siMenor, noCabe)
	e.cmpImm(rdi, 1)
	e.jcc(siIgual, uno)
	e.cmpImm(rdi, 2)
	e.jcc(siIgual, dos)
	e.movImm(rcx, 1<<32)
	e.jmp(mira)
	e.aqui(uno)
	e.movImm(rcx, 1<<8)
	e.jmp(mira)
	e.aqui(dos)
	e.movImm(rcx, 1<<16)
	e.aqui(mira)
	e.cmp(rdx, rcx)
	e.jcc(siMayorOIgual, noCabe)
	e.mov(rax, rdx)
	guardaCon := []etiqueta{e.nueva(), e.nueva()}
	e.cmpImm(rdi, 1)
	e.jcc(siIgual, guardaCon[0])
	e.cmpImm(rdi, 2)
	e.jcc(siIgual, guardaCon[1])
	e.guardaAncho(4)
	e.jmp(hecho)
	e.aqui(guardaCon[0])
	e.guardaAncho(1)
	e.jmp(hecho)
	e.aqui(guardaCon[1])
	e.guardaAncho(2)
	e.jmp(hecho)
	e.aqui(ocho)
	e.mov(rax, rdx)
	e.guardaAncho(8)
	e.aqui(hecho)
	e.movImm(rax, 0)
	e.ret()
	e.aqui(noCabe)
	e.movImm(rax, noCabeAhi)
	e.ret()

	// rtLargo: el largo del valor de rax/rdx en rdx, con rax a etiquetaNumero.
	// Si no tiene largo, rax queda a 0.
	noTiene, deRegion := e.nueva(), e.nueva()
	e.aqui(c.rtLargo)
	e.cmpImm(rax, etiquetaTexto)
	e.jcc(siDistinto, deRegion)
	e.lee(rdx, rdx, 0)
	e.movImm(rax, etiquetaNumero)
	e.ret()
	e.aqui(deRegion)
	e.mov(rcx, rax)
	e.andImm(rcx, 0xFF)
	e.cmpImm(rcx, etiquetaRegion)
	e.jcc(siDistinto, noTiene)
	e.mov(rdx, rax)
	e.shr(rdx, 16)
	e.movImm(rax, etiquetaNumero)
	e.ret()
	e.aqui(noTiene)
	e.movImm(rax, 0)
	e.ret()

	c.emitirIguales()
	c.emitirRegion()
	c.emitirCopia()
	if c.usaBlake {
		c.emitirBlake()
	}

	// rtAviso llega con el numero del aviso en rax y la linea en rcx.
	e.aqui(c.rtAviso)
	for i, aviso := range avisosDeRutina {
		otro := e.nueva()
		e.cmpImm(rax, int32(-1-i))
		e.jcc(siDistinto, otro)
		pista := aviso[1]
		if c.programa {
			pista = ""
		}
		e.movSimbolo(rdx, c.texto(aviso[0]), 0)
		e.movSimbolo(rbx, c.texto(pista), 0)
		e.jmp(c.rtPanico)
		e.aqui(otro)
	}

	// rtPanico: el mensaje en rdx, la linea en rcx y la pista en rbx.
	e.aqui(c.rtPanico)
	e.movImm(rax, etiquetaTexto)
	for _, r := range []int{rdx, rcx, rbx} {
		e.push(r)
		e.push(rax)
	}
	e.call(c.funciones["nucleo_panico"].entrada)
}

// emitirIguales compara dos valores de cualquier tipo, el de rax/rdx y el de
// rcx/rbx. De tipos distintos nunca son iguales, igual que en el interprete.
// Dos textos se comparan letra a letra en el preludio; dos regiones son
// iguales si cubren la misma memoria.
func (c *compiladorNucleo) emitirIguales() {
	e := c.e
	falso, textos := e.nueva(), e.nueva()
	e.aqui(c.rtIguales)
	e.cmp(rax, rcx)
	e.jcc(siDistinto, falso)
	e.cmpImm(rax, etiquetaTexto)
	e.jcc(siIgual, textos)
	e.cmp(rdx, rbx)
	e.jcc(siDistinto, falso)
	e.movImm(rdx, 1)
	e.movImm(rax, etiquetaBooleano)
	e.ret()
	e.aqui(falso)
	e.movImm(rdx, 0)
	e.movImm(rax, etiquetaBooleano)
	e.ret()
	e.aqui(textos)
	e.push(rdx)
	e.push(rax)
	e.push(rbx)
	e.push(rcx)
	e.call(c.funciones["nucleo_textos_iguales"].entrada)
	e.addImm(rsp, 32)
	e.ret()
}

// emitirRegion mira los tres datos que quien llama ha dejado en la pila, por
// debajo de la vuelta.
func (c *compiladorNucleo) emitirRegion() {
	e := c.e
	malDato, malAncho, vacia, fuera := e.nueva(), e.nueva(), e.nueva(), e.nueva()
	e.aqui(c.rtRegion)
	e.mov(rsi, rsp)
	for i := int32(0); i < 3; i++ {
		e.lee(rax, rsi, 8+16*i)
		e.cmpImm(rax, etiquetaNumero)
		e.jcc(siDistinto, malDato)
	}
	e.lee(rdi, rsi, 16)
	e.lee(rcx, rsi, 32)
	e.lee(rbx, rsi, 48)

	bueno := e.nueva()
	for _, ancho := range []int32{1, 2, 4, 8} {
		e.cmpImm(rdi, ancho)
		e.jcc(siIgual, bueno)
	}
	e.jmp(malAncho)
	e.aqui(bueno)
	e.cmpImm(rcx, 1)
	e.jcc(siMenor, vacia)

	e.cmpImm(rbx, 0)
	e.jcc(siMenor, fuera)
	e.cmpImm(rbx, memoriaVisible)
	e.jcc(siMayor, fuera)
	e.cmpImm(rcx, memoriaVisible)
	e.jcc(siMayor, fuera)
	e.mov(rax, rcx)
	e.imul(rax, rdi)
	e.add(rax, rbx)
	e.cmpImm(rax, memoriaVisible)
	e.jcc(siMayor, fuera)

	e.mov(rax, rcx)
	e.shl(rax, 16)
	e.mov(rdx, rdi)
	e.shl(rdx, 8)
	e.add(rax, rdx)
	e.addImm(rax, etiquetaRegion)
	e.mov(rdx, rbx)
	e.ret()
	c.vuelveCon(malDato, regionSinNumeros)
	c.vuelveCon(malAncho, anchoRaro)
	c.vuelveCon(vacia, regionVacia)
	c.vuelveCon(fuera, regionFuera)
}

func (c *compiladorNucleo) vuelveCon(sitio etiqueta, aviso int64) {
	c.e.aqui(sitio)
	c.e.movImm(rax, aviso)
	c.e.ret()
}

// emitirCopia encuentra en la pila, por debajo de la vuelta, los cinco datos
// de "copia_region".
func (c *compiladorNucleo) emitirCopia() {
	e := c.e
	const (
		cuantos = 8
		desde2  = 24
		origen  = 40
		desde1  = 56
		destino = 72
	)
	malNumero, malaRegion, otroAncho, fuera := e.nueva(), e.nueva(), e.nueva(), e.nueva()
	e.aqui(c.rtCopia)
	e.mov(rsi, rsp)
	for _, sitio := range []int32{cuantos, desde2, desde1} {
		e.lee(rax, rsi, sitio)
		e.cmpImm(rax, etiquetaNumero)
		e.jcc(siDistinto, malNumero)
	}
	for _, sitio := range []int32{origen, destino} {
		e.lee(rdx, rsi, sitio)
		e.andImm(rdx, 0xFF)
		e.cmpImm(rdx, etiquetaRegion)
		e.jcc(siDistinto, malaRegion)
	}
	e.lee(rcx, rsi, origen)
	e.shl(rcx, 48)
	e.lee(rbx, rsi, destino)
	e.shl(rbx, 48)
	e.cmp(rcx, rbx)
	e.jcc(siDistinto, otroAncho)

	e.lee(rcx, rsi, cuantos+8)
	e.cmpImm(rcx, 0)
	e.jcc(siMenor, fuera)
	for _, par := range [][2]int32{{desde1, destino}, {desde2, origen}} {
		e.lee(rbx, rsi, par[0]+8)
		e.cmpImm(rbx, 1)
		e.jcc(siMenor, fuera)
		e.lee(rax, rsi, par[1])
		e.shr(rax, 16)
		// Por resta: sumar el inicio y la cuenta, que vienen de fuera, podria
		// desbordar y dar por buena una copia que no lo es.
		e.cmp(rcx, rax)
		e.jcc(siMayor, fuera)
		e.sub(rax, rcx)
		e.addImm(rax, 1)
		e.cmp(rbx, rax)
		e.jcc(siMayor, fuera)
	}

	e.lee(rbx, rsi, origen)
	e.shr(rbx, 8)
	e.andImm(rbx, 0xFF)
	e.lee(rax, rsi, desde1+8)
	e.subImm(rax, 1)
	e.imul(rax, rbx)
	e.lee(rdi, rsi, destino+8)
	e.add(rdi, rax)
	e.lee(rax, rsi, desde2+8)
	e.subImm(rax, 1)
	e.imul(rax, rbx)
	e.lee(rdx, rsi, origen+8)
	e.add(rdx, rax)
	e.imul(rcx, rbx)
	e.mov(rsi, rdx)
	e.mov(rbx, rcx)

	atras, listo := e.nueva(), e.nueva()
	e.cmp(rdi, rsi)
	e.jcc(siMayor, atras)
	e.bytes(0xFC) // cld
	e.shr(rcx, 3)
	e.bytes(0xF3, 0x48, 0xA5) // rep movsq
	e.mov(rcx, rbx)
	e.andImm(rcx, 7)
	e.bytes(0xF3, 0xA4) // rep movsb
	e.jmp(listo)
	e.aqui(atras)
	e.add(rdi, rbx)
	e.add(rsi, rbx)
	e.subImm(rdi, 1)
	e.subImm(rsi, 1)
	e.bytes(0xFD) // std
	e.andImm(rcx, 7)
	e.bytes(0xF3, 0xA4) // rep movsb
	e.mov(rcx, rbx)
	e.shr(rcx, 3)
	e.subImm(rdi, 7)
	e.subImm(rsi, 7)
	e.bytes(0xF3, 0x48, 0xA5) // rep movsq
	e.bytes(0xFC)             // cld
	e.aqui(listo)
	e.movImm(rax, etiquetaNada)
	e.movImm(rdx, 0)
	e.ret()
	c.vuelveCon(malNumero, copiaSinNumeros)
	c.vuelveCon(malaRegion, copiaSinRegiones)
	c.vuelveCon(otroAncho, copiaDeOtroAncho)
	c.vuelveCon(fuera, copiaFuera)
}

// Las 20 palabras del contexto de una tarea, de abajo arriba: los 15
// registros (r15 a r8, rdi, rsi, rbp, rbx, rdx, rcx, rax) y lo que mete el
// procesador (rip, cs, rflags, rsp, ss). El contexto es la direccion de la
// primera. Cambiar de tarea es dejar otra en su sitio: al salir se recupera
// lo que diga la variable, sea o no lo que entro.
//
// La funcion corre en una sola pila aparte, como en seL4, y no en la de cada
// tarea: sus marcos no cabrian en la pagina que tiene cada una para esto. Y
// como las interrupciones estan cerradas mientras dura, nada la pisa.
func (c *compiladorNucleo) entrarEnAtencion() {
	e := c.e
	// Un programa puede entrar con la bandera de direccion al reves, y el
	// nucleo borra sus marcos con rep stosq: iria hacia abajo, pisando lo que
	// el programa quisiera.
	e.bytes(0xFC) // cld
	for _, r := range []int{rax, rcx, rdx, rbx, rbp, rsi, rdi} {
		e.push(r)
	}
	e.guardaAltos()
	e.guardaAbs("contexto", rsp)
	e.movSimbolo(rsp, "pila_atencion_tope", 0)
	e.movSimbolo(rax, "suelo_atencion", 0)
	e.guardaAbs("suelo", rax)
}

// entraEnLasTablasDelNucleo pasa a las tablas que dijo tablas_al_entrar si la
// interrupcion llega de un programa. desp es donde queda cs en la pila. Con
// las tablas del nucleo puestas mientras corre un programa, un procesador que
// lee por adelantado (Meltdown) le deja ver por tiempos lo que no le deja
// leer: lo que no esta en sus tablas no lo puede adivinar.
func (c *compiladorNucleo) entraEnLasTablasDelNucleo(desp byte) {
	e := c.e
	dentro, sin := e.nueva(), e.nueva()
	e.bytes(0xF6, 0x44, 0x24, desp, 3) // test byte [rsp+desp], 3: el anillo de cs
	e.jcc(siIgual, dentro)
	e.push(rax)
	e.leeAbs(rax, "cr3_entrar")
	e.bytes(0x48, 0x85, 0xC0) // test rax, rax
	e.jcc(siIgual, sin)
	e.bytes(0x0F, 0x22, 0xD8) // mov cr3, rax
	e.aqui(sin)
	e.pop(rax)
	e.aqui(dentro)
}

func (c *compiladorNucleo) salirDeAtencion() {
	e := c.e
	e.movSimbolo(rax, "pila_suelo", 0)
	e.guardaAbs("suelo", rax)
	e.leeAbs(rsp, "contexto")
	// Las tablas de quien sigue, si el sistema las ha dicho y no son las que
	// ya hay: cargar las mismas solo vaciaria la cache de traducciones. Desde
	// aqui hasta iretq todo esta en las paginas de entrada, y la pila es la
	// de entrada de esa tarea, que el sistema pone tambien en sus tablas.
	sigue := e.nueva()
	e.leeAbs(rax, "cr3_volver")
	e.bytes(0x48, 0x85, 0xC0) // test rax, rax
	e.jcc(siIgual, sigue)
	e.bytes(0x0F, 0x20, 0xD9) // mov rcx, cr3
	e.cmp(rcx, rax)
	e.jcc(siIgual, sigue)
	e.bytes(0x0F, 0x22, 0xD8) // mov cr3, rax
	e.aqui(sigue)
	// Los segmentos no los guarda nadie. En 64 bits no sirven para nada, pero
	// un programa puede dejar ahi un numero y el siguiente lo leeria.
	e.bytes(0x31, 0xC0) // xor eax, eax
	for _, segmento := range []byte{0xD8, 0xC0, 0xE0, 0xE8} {
		e.bytes(0x8E, segmento) // ds, es, fs, gs
	}
	e.devuelveAltos()
	for _, r := range []int{rdi, rsi, rbp, rbx, rdx, rcx, rax} {
		e.pop(r)
	}
	e.bytes(0x48, 0xCF) // iretq
}

// Las excepciones que meten en la pila un codigo de error. Las demas no, y
// para que todas lleguen igual al aviso, a esas se les mete un 0 a mano.
var conCodigoDeError = map[int]bool{8: true, 10: true, 11: true, 12: true, 13: true, 14: true,
	17: true, 21: true, 29: true, 30: true}

// emitirTrampas pone una entrada para cada una de las 256 interrupciones.
// Al arrancar todas apuntan aqui, y lo que no tenga una funcion que lo
// atienda acaba en un aviso que dice cual fue. Sin esto, una interrupcion
// sin dueño o un fallo del procesador reiniciaban la maquina sin decir
// nada. Cada entrada mide 16 bytes justos para que el arranque las pueda
// recorrer sumando.
func (c *compiladorNucleo) emitirTrampas() {
	e := c.e
	comun := e.nueva()
	e.marca("trampas")
	for v := 0; v < 256; v++ {
		inicio := len(e.b)
		if !conCodigoDeError[v] {
			e.bytes(0x6A, 0x00) // push 0
		}
		e.bytes(0x68) // push el numero de la interrupcion
		e.d32(uint32(v))
		e.jmp(comun)
		for len(e.b)-inicio < 16 {
			e.bytes(0x90)
		}
	}

	// Una excepcion en el anillo 3 es cosa de ese programa: va a quien el
	// sistema haya dicho, con el numero y el codigo fuera de la pila para que
	// quede el mismo contexto que deja cualquier interrupcion. Lo que no
	// viene de un programa, o si nadie se encarga, sigue al aviso rojo.
	nucleo := e.nueva()
	e.aqui(comun)
	e.bytes(0xFA, 0xFC) // cli; cld
	c.entraEnLasTablasDelNucleo(24)
	e.bytes(0x48, 0x83, 0x3C, 0x24, 32) // cmp qword [rsp], 32
	e.jcc(siMayorOIgual, nucleo)
	e.bytes(0xF6, 0x44, 0x24, 24, 3) // test byte [rsp+24], 3: el anillo de cs
	e.jcc(siIgual, nucleo)
	e.bytes(0x48, 0x83, 0x3C, 0x25) // cmp qword [manejador_fallos], 0
	e.ref(4, "manejador_fallos", 0)
	e.bytes(0)
	e.jcc(siIgual, nucleo)
	e.bytes(0x8F, 0x04, 0x25) // pop [fallo_numero]
	e.ref(4, "fallo_numero", 0)
	e.bytes(0x8F, 0x04, 0x25) // pop [fallo_codigo]
	e.ref(4, "fallo_codigo", 0)
	e.bytes(0xFF, 0x24, 0x25) // jmp [manejador_fallos]
	e.ref(4, "manejador_fallos", 0)

	// En la pila: el numero, el codigo de error y la direccion donde iba.
	// De aqui no se vuelve, asi que se empieza una pila nueva: la de antes
	// puede ser justo lo que se rompio.
	e.aqui(nucleo)
	e.mov(rsi, rsp)
	e.lee(rbx, rsi, 0)
	e.lee(rcx, rsi, 8)
	e.lee(rdi, rsi, 16)
	e.bytes(0x0F, 0x20, 0xD2) // mov rdx, cr2: la direccion de un fallo de pagina
	e.movSimbolo(rsp, "pila_tope", 0)
	e.movSimbolo(rax, "pila_suelo", 0)
	e.guardaAbs("suelo", rax)
	for _, r := range []int{rbx, rcx, rdi, rdx} {
		e.push(r)
		e.movImm(rax, etiquetaNumero)
		e.push(rax)
	}
	e.call(c.funciones["nucleo_excepcion"].entrada)
}

func (c *compiladorNucleo) emitirImagenes() {
	for i, imagen := range c.imagenes {
		c.e.alinea(8)
		c.e.marca("programa:" + itoa(i))
		c.e.bytes(imagen...)
	}
}

// Los textos van detras del codigo con su largo delante, en bytes de UTF-8.
func (c *compiladorNucleo) emitirTextos() {
	e := c.e
	ordenados := make([]string, len(c.textos))
	for t, simbolo := range c.textos {
		n := 0
		for _, r := range strings.TrimPrefix(simbolo, "texto:") {
			n = n*10 + int(r-'0')
		}
		ordenados[n] = t
	}
	for _, t := range ordenados {
		e.alinea(8)
		e.marca(c.textos[t])
		e.d64(uint64(len(t)))
		e.bytes([]byte(t)...)
	}
}

// borraElNucleo es lo ultimo que hace un nucleo antes de apagar o reiniciar:
// pone a cero sus pilas y sus globales, que desde Fal no se pueden borrar
// porque el propio bucle que borra vive en ellas. Lo que se borra empieza
// despues de los descriptores: las tablas de paginas del arranque, la IDT y el
// TSS se quedan, porque son con lo que sigue corriendo esto. Con puerto 0
// reinicia; con otro, manda el valor de 16 bits a ese puerto (el PM1a_CNT de
// ACPI para apagar) y, si el ordenador sigue, se para sin volver a nada.
func (c *compiladorNucleo) borraElNucleo(args []Expresion, ln int) *ErrorFal {
	e := c.e
	if err := c.dosValores(args[0], args[1]); err != nil {
		return err
	}
	c.exige(rax, etiquetaNumero, ln, `"borra_el_nucleo_y_sal" necesita el puerto como numero.`, "")
	c.exige(rcx, etiquetaNumero, ln, `"borra_el_nucleo_y_sal" necesita el valor como numero.`, "")
	fuera := c.panico(ln, "El puerto y el valor de borra_el_nucleo_y_sal van de 0 a 65535.", "")
	e.cmpImm(rdx, 0)
	e.jcc(siMenor, fuera)
	e.cmpImm(rdx, 65535)
	e.jcc(siMayor, fuera)
	e.cmpImm(rbx, 0)
	e.jcc(siMenor, fuera)
	e.cmpImm(rbx, 65535)
	e.jcc(siMayor, fuera)
	// Desde aqui no se toca la pila: rep stosq la va a dejar a cero.
	e.mov(rsi, rdx)
	e.bytes(0xFA) // cli
	e.movSimbolo(rax, "pml4", 0)
	e.bytes(0x0F, 0x22, 0xD8) // mov cr3, rax
	e.movSimbolo(rdi, "descriptores_fin", 0)
	e.movSimbolo(rcx, "fin_nucleo", 0)
	e.sub(rcx, rdi)
	e.shr(rcx, 3)
	e.bytes(0x31, 0xC0)       // xor eax, eax
	e.bytes(0xF3, 0x48, 0xAB) // rep stosq
	// Los ceros tienen que llegar a la memoria de verdad y no quedarse en la
	// cache, que es lo que se pierde al cortar la corriente.
	e.bytes(0x0F, 0x09) // wbinvd
	reinicia := e.nueva()
	e.cmpImm(rsi, 0)
	e.jcc(siIgual, reinicia)
	e.mov(rdx, rsi)
	e.mov(rax, rbx)
	e.salePalabra()
	esperaUnPoco(e)
	e.bytes(0xFA, 0xF4, 0xEB, 0xFD) // cli; hlt; jmp al hlt
	e.aqui(reinicia)
	// Primero el controlador del teclado y luego el registro 0xCF9 del
	// chipset: un portatil sin 8042 no hace caso a lo primero.
	e.movImm(rdx, 0x64)
	e.movImm(rax, 0xFE)
	e.salePuerto()
	esperaUnPoco(e)
	e.movImm(rdx, 0xCF9)
	e.movImm(rax, 2)
	e.salePuerto()
	esperaUnPoco(e)
	e.movImm(rax, 0x0E)
	e.salePuerto()
	esperaUnPoco(e)
	e.bytes(0xFA, 0xF4, 0xEB, 0xFD)
	return nil
}

func esperaUnPoco(e *ensamblador) {
	e.bytes(0xB9, 0x00, 0x00, 0x00, 0x04) // mov ecx, 64 millones
	e.bytes(0xE2, 0xFE)                   // loop a si mismo
}
