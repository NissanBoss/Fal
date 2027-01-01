package main

// El compilador del nucleo: convierte un programa de Fal en una imagen que un
// ordenador arranca sin ningun sistema operativo debajo.
//
// Compila un Fal mas pequeño que el del interprete. Hay numeros enteros de 64
// bits, textos escritos en el programa, verdadero, falso, nada y regiones de
// memoria, y hay funciones. No hay listas ni decimales porque los dos
// necesitan pedir memoria mientras el programa corre, y en un nucleo eso es
// precisamente lo que todavia no existe: lo tendra que escribir el propio
// sistema operativo.
//
// Cada valor ocupa dos palabras, su etiqueta y su dato, y todas las
// operaciones miran la etiqueta antes de hacer nada. Asi un numero nunca se
// puede usar como direccion: la unica manera de tocar memoria es una region,
// y cada acceso a una region comprueba que no se sale. Con eso desaparece la
// clase de fallo que mas agujeros ha dado en los nucleos escritos en C.

import (
	_ "embed"
	"encoding/binary"
	"sort"
	"strings"
)

//go:embed nucleo/preludio.fal
var preludioNucleo string

//go:embed nucleo/programa.fal
var preludioPrograma string

const (
	etiquetaNada = iota
	etiquetaNumero
	etiquetaBooleano
	etiquetaTexto
	etiquetaRegion
)

type funcionNucleo struct {
	nombre   string
	params   []string
	cuerpo   []Instruccion
	linea    int
	entrada  etiqueta
	preludio bool
	// Las que vienen de un archivo con "usa": sus lineas, para los avisos, y
	// la linea del usa, para que el error señale algo del archivo compilado.
	lineas []string
	ruta   string
	usaEn  int
	usada  bool
}

type bucleNucleo struct{ sigue, sale etiqueta }

type panicoPendiente struct {
	sitio                 etiqueta
	mensaje, donde, pista string
	deRutina              bool // el mensaje lo dice el numero que deja la rutina
}

// recogida es lo que hay que saber de un programa antes de traducirlo: sus
// funciones, sus globales y donde vive cada nombre. La comparten los dos
// compiladores, el del nucleo y el de la web.
type recogida struct {
	funciones  map[string]*funcionNucleo
	orden      []*funcionNucleo
	globales   map[string]int
	integradas map[string][2]int
	sitio      string // con lo que empiezan los avisos: "En el nucleo"
	nueva      func() etiqueta
	leer       func(ruta string) (string, error)
	usados     map[*InsUsa]bool
	yaUsados   map[string]bool

	// Lo de la funcion que se esta compilando.
	lineas     []string
	ruta       string
	enPreludio bool
	arriba     bool // el cuerpo del programa, fuera de toda funcion
	locales    map[string]int32
}

func nuevaRecogida(sitio string, integradas map[string][2]int, nueva func() etiqueta,
	leer func(string) (string, error)) recogida {
	return recogida{
		sitio: sitio, integradas: integradas, nueva: nueva, leer: leer,
		funciones: map[string]*funcionNucleo{},
		globales:  map[string]int{},
		usados:    map[*InsUsa]bool{},
		yaUsados:  map[string]bool{},
	}
}

type compiladorNucleo struct {
	recogida
	e         *ensamblador
	prueba    bool
	textos    map[string]string
	pilaRota  etiqueta
	rtLugar   etiqueta
	rtLee     etiqueta
	rtPon     etiqueta
	rtLargo   etiqueta
	rtRegion  etiqueta
	rtCopia   etiqueta
	rtBlake   etiqueta
	usaBlake  bool
	rtIguales etiqueta
	rtPanico  etiqueta
	rtAviso   etiqueta
	// Las funciones que atienden alguna interrupcion. Cada una necesita su
	// propia entrada, que guarda los registros y vuelve con iretq.
	atenciones map[string]bool
	// Lo mismo para los fallos de los programas: cada una, con sus tres datos.
	fallos map[string]bool

	programa bool
	// Los programas que el sistema lleva dentro, ya compilados.
	incluidos map[string]int
	imagenes  [][]byte

	// Lo de la funcion que se esta compilando.
	huecos     int
	bucles     []bucleNucleo
	salida     etiqueta
	pendientes []panicoPendiente
	yaAvisado  map[string]etiqueta
	// Donde van el tamaño del marco y las palabras a limpiar, que no se
	// saben hasta haber compilado el cuerpo entero.
	marco [2]int
}

// opcionesNucleo: con prueba, al terminar o al reventar avisa a QEMU para que
// se cierre. Con programa, sale un programa suelto para que lo cargue un
// sistema, en vez de una imagen que arranca. leer es como se llega a los
// archivos de incluye_programa e incluye_archivo, que en la web no existen.
type opcionesNucleo struct {
	prueba   bool
	programa bool
	leer     func(ruta string) (string, error)
}

// compilarNucleo devuelve la imagen lista para arrancar.
func compilarNucleo(fuente string, prueba bool) ([]byte, *ErrorFal) {
	return compilarImagen(fuente, opcionesNucleo{prueba: prueba})
}

func compilarImagen(fuente string, op opcionesNucleo) ([]byte, *ErrorFal) {
	usuario, err := armarFuente(fuente)
	if err != nil {
		return nil, err
	}
	textoPreludio := preludioNucleo
	base := int64(cargaEn)
	if op.programa {
		textoPreludio, base = preludioPrograma, cargaPrograma
	}
	preludio, err := armarFuente(textoPreludio)
	if err != nil {
		err.Mensaje = "El preludio del nucleo no compila: " + err.Mensaje
		return nil, err
	}

	e := nuevoEnsamblador(base)
	c := &compiladorNucleo{
		recogida: nuevaRecogida("En el nucleo", integradasNucleo, e.nueva, op.leer),
		e:        e, prueba: op.prueba, programa: op.programa,
		textos:    map[string]string{},
		incluidos: map[string]int{},
		fallos:    map[string]bool{},
	}
	c.pilaRota, c.rtLugar, c.rtLee, c.rtPon, c.rtLargo = e.nueva(), e.nueva(), e.nueva(), e.nueva(), e.nueva()
	c.rtBlake = e.nueva()
	c.rtRegion, c.rtCopia, c.rtIguales, c.rtPanico, c.rtAviso = e.nueva(), e.nueva(), e.nueva(), e.nueva(), e.nueva()
	c.atenciones = map[string]bool{}

	lineasPreludio := strings.Split(textoPreludio, "\n")
	lineasUsuario := strings.Split(fuente, "\n")
	if err := c.recogerFunciones(preludio, true, nil, "", 0); err != nil {
		return nil, err
	}
	if err := c.recogerUsados(usuario); err != nil {
		return nil, err
	}
	if err := c.recogerFunciones(usuario, false, nil, "", 0); err != nil {
		return nil, err
	}
	if err := c.recogerGlobales(preludio, true); err != nil {
		return nil, err
	}
	if err := c.recogerGlobales(usuario, false); err != nil {
		return nil, err
	}

	principal := e.nueva()
	if op.programa {
		emitirCabeceraPrograma(e)
		emitirEntradaPrograma(e, principal)
	} else {
		emitirCabecera(e)
		emitirArranque(e, principal, op.prueba)
	}

	// El programa de arriba es una funcion mas, sin parametros, en la que
	// los nombres son globales. Primero va el preludio, que prepara lo que
	// el resto da por hecho.
	e.aqui(principal)
	c.empezarFuncion()
	c.arriba = true
	c.lineas, c.enPreludio = lineasPreludio, true
	if err := c.bloque(sinFunciones(preludio)); err != nil {
		return nil, err
	}
	c.lineas, c.enPreludio = lineasUsuario, false
	if err := c.bloque(sinFunciones(usuario)); err != nil {
		return nil, err
	}
	c.terminarFuncion()

	// La lista crece mientras se recorre: de un archivo que se trae con "usa"
	// solo entran las funciones que alguien llama. Con todas, el navegador y
	// el programa de Tor de FalOS cargaban con cuentas ajenas y no cabian.
	for i := 0; i < len(c.orden); i++ {
		f := c.orden[i]
		c.lineas, c.enPreludio, c.ruta = lineasUsuario, f.preludio, f.ruta
		if f.preludio {
			c.lineas = lineasPreludio
		}
		if f.lineas != nil {
			c.lineas = f.lineas
		}
		if err := c.funcion(f); err != nil {
			if f.ruta != "" {
				return nil, enArchivo(err, f.ruta, f.usaEn)
			}
			return nil, err
		}
	}

	c.emitirRutinas()
	c.emitirTextos()
	c.emitirImagenes()
	if op.programa {
		colocarBSSPrograma(e, len(c.globales))
	} else {
		colocarBSS(e, len(c.globales))
	}
	if falta := e.resolver(); falta != "" {
		return nil, nuevoError("Fallo del compilador del nucleo: no encuentro "+falta+".", 0,
			"Esto no es culpa de tu programa. Avisa en el foro con el programa que lo provoca.", ClasePrograma)
	}
	return e.b, nil
}

func armarFuente(fuente string) ([]Instruccion, *ErrorFal) {
	piezas, err := leer(quitarBOM(fuente))
	if err != nil {
		return nil, err
	}
	return armar(piezas)
}

func sinFunciones(programa []Instruccion) []Instruccion {
	var salida []Instruccion
	for _, ins := range programa {
		if _, es := ins.(*InsFuncion); !es {
			salida = append(salida, ins)
		}
	}
	return salida
}

// Lo que sabe hacer el nucleo sin que nadie lo escriba, con los datos que
// pide cada una. Las que empiezan por nucleo_ solo las usa el preludio.
var integradasNucleo = map[string][2]int{
	"region":          {2, 3},
	"largo":           {1, 1},
	"cociente":        {2, 2},
	"lee_puerto":      {1, 1},
	"lee_palabra":     {1, 1},
	"pon_en_puerto":   {2, 2},
	"congela":         {0, 0},
	"nucleo_etiqueta": {1, 1},

	"atiende_interrupcion":     {2, 2},
	"activa_interrupciones":    {0, 0},
	"desactiva_interrupciones": {0, 0},
	"espera_interrupcion":      {0, 0},
	"vacia_caches":             {0, 0},
	"borra_el_nucleo_y_sal":    {2, 2},

	"datos_de_arranque": {0, 0},
	"final_del_nucleo":  {0, 0},
	"inicio_del_codigo": {0, 0},
	"final_del_codigo":  {0, 0},
	"hay_no_ejecutar":   {0, 0},
	"usa_tablas":        {1, 1},

	"inicio_de_la_entrada":       {0, 0},
	"final_de_la_entrada":        {0, 0},
	"inicio_de_los_descriptores": {0, 0},
	"final_de_los_descriptores":  {0, 0},
	"tablas_al_entrar":           {1, 1},
	"tablas_al_volver":           {1, 1},

	"contexto":           {0, 0},
	"pon_contexto":       {1, 1},
	"pila_de_entrada":    {1, 1},
	"atiende_llamadas":   {1, 1},
	"atiende_fallos":     {1, 1},
	"llama_al_sistema":   {1, 3},
	"incluye_programa":   {1, 1},
	"incluye_archivo":    {1, 1},
	"huella_de_programa": {1, 1},
	"mapa_de_puertos":    {0, 0},
	"pon_palabra":        {2, 2},
	"pon_doble":          {2, 2},
	"lee_doble":          {1, 1},
	"copia_region":       {5, 5},
	"o_exclusivo":        {2, 2},
	"suma_doble":         {2, 2},

	"suma_cuadruple":        {2, 2},
	"producto_cuadruple":    {2, 2},
	"o_exclusivo_cuadruple": {2, 2},
	"gira_cuadruple":        {2, 2},
	"mitad_baja":            {1, 1},
	"mitad_alta":            {1, 1},
	"hay_azar":              {0, 0},
	"azar_del_procesador":   {0, 0},
	"gira_doble":            {2, 2},
	"mezcla_blake":          {2, 2},
}

// Lo que no tiene sentido en un programa porque habla de cosas que solo
// existen en el nucleo. El resto de lo privilegiado (los puertos, cli, hlt,
// usa_tablas) si compila: lo para el procesador, que es quien manda. Pararlo
// aqui no protegeria nada, porque un programa no tiene por que venir de este
// compilador.
var soloEnElNucleo = map[string]bool{
	"atiende_interrupcion": true, "contexto": true, "pon_contexto": true, "pila_de_entrada": true,
	"atiende_llamadas": true, "atiende_fallos": true, "incluye_programa": true,
	"huella_de_programa": true,
	"mapa_de_puertos":    true, "inicio_de_la_entrada": true, "final_de_la_entrada": true,
	"inicio_de_los_descriptores": true, "final_de_los_descriptores": true,
	"tablas_al_entrar": true, "tablas_al_volver": true, "borra_el_nucleo_y_sal": true,
}

// recogerUsados mete en el programa las funciones de los archivos que trae
// con "usa". Solo funciones: el sistema y un programa comparten el cifrado, y
// una global de ese archivo viviria en dos sitios distintos sin que se notara.
func (c *recogida) recogerUsados(programa []Instruccion) *ErrorFal {
	for _, ins := range programa {
		u, es := ins.(*InsUsa)
		if !es {
			continue
		}
		literal, es := u.Ruta.(*ExValor)
		ruta := ""
		if es {
			ruta, es = literal.V.(string)
		}
		if !es || u.Apodo != "" {
			return nuevoError(c.sitio+`, "usa" lleva solo la ruta, escrita entre comillas.`, u.Ln,
				"Se junta al compilar, asi que no puede salir de una cuenta ni llevar apodo.", ClaseValor)
		}
		c.usados[u] = true
		if c.yaUsados[ruta] {
			continue
		}
		c.yaUsados[ruta] = true
		if c.leer == nil {
			return nuevoError(`Aqui no hay archivos que leer para "usa".`, u.Ln, "", ClaseValor)
		}
		fuente, e := c.leer(ruta)
		if e != nil {
			return nuevoError(`No pude abrir "`+ruta+`".`, u.Ln,
				"La ruta se cuenta desde la carpeta del archivo que se compila.", ClaseValor)
		}
		fuente = quitarBOM(fuente)
		piezas, err := armarFuente(fuente)
		if err != nil {
			return enArchivo(err, ruta, u.Ln)
		}
		for _, otra := range piezas {
			if _, es := otra.(*InsFuncion); !es {
				return enArchivo(nuevoError(c.sitio+`, un archivo que se trae con "usa" solo puede tener funciones.`,
					otra.linea(), "Las constantes y las variables van en el archivo que lo usa.", ClaseSintaxis), ruta, u.Ln)
			}
		}
		if err := c.recogerFunciones(piezas, false, strings.Split(fuente, "\n"), ruta, u.Ln); err != nil {
			return enArchivo(err, ruta, u.Ln)
		}
	}
	return nil
}

func enArchivo(err *ErrorFal, ruta string, ln int) *ErrorFal {
	err.Mensaje = ruta + ", linea " + itoa(err.Linea) + ": " + err.Mensaje
	err.Linea = ln
	return err
}

func (c *recogida) recogerFunciones(programa []Instruccion, preludio bool, lineas []string, ruta string, usaEn int) *ErrorFal {
	for _, ins := range programa {
		f, es := ins.(*InsFuncion)
		if !es {
			continue
		}
		nombre := clave(f.Nombre)
		if err := c.nombrePermitido(nombre, f.Ln, preludio); err != nil {
			return err
		}
		if _, hay := c.integradas[nombre]; hay {
			return nuevoError(`Ya hay una funcion "`+nombre+`" de serie.`, f.Ln,
				"Ponle otro nombre a la tuya.", ClaseNombre)
		}
		if _, hay := c.funciones[nombre]; hay {
			return nuevoError(`La funcion "`+nombre+`" esta escrita dos veces.`, f.Ln, "", ClaseNombre)
		}
		var params []string
		for _, p := range f.Parametros {
			params = append(params, clave(p))
		}
		nueva := &funcionNucleo{nombre: nombre, params: params, cuerpo: f.Cuerpo, linea: f.Ln,
			entrada: c.nueva(), preludio: preludio, lineas: lineas, ruta: ruta, usaEn: usaEn}
		c.funciones[nombre] = nueva
		if ruta == "" {
			c.orden = append(c.orden, nueva)
		}
	}
	return nil
}

func (c *recogida) nombrePermitido(nombre string, linea int, preludio bool) *ErrorFal {
	if !preludio && strings.HasPrefix(nombre, "nucleo_") {
		return nuevoError(`Los nombres que empiezan por "nucleo_" son del compilador.`, linea,
			"Ponle otro nombre.", ClaseNombre)
	}
	return nil
}

// recogerGlobales apunta todo lo que se guarda arriba, fuera de las
// funciones, y lo que las funciones comparten. Se hace antes de compilar
// nada para que una funcion pueda leer una global que se guarda mas abajo
// en el archivo, igual que en el interprete.
func (c *recogida) recogerGlobales(programa []Instruccion, preludio bool) *ErrorFal {
	arriba := map[string]bool{}
	compartidos := map[string]bool{}
	recogerNombres(sinFunciones(programa), arriba, compartidos)
	for _, ins := range programa {
		if f, es := ins.(*InsFuncion); es {
			recogerNombres(f.Cuerpo, map[string]bool{}, compartidos)
		}
	}
	for nombre := range compartidos {
		arriba[nombre] = true
	}
	for _, nombre := range ordenados(arriba) {
		if err := c.nombrePermitido(nombre, 0, preludio); err != nil {
			return err
		}
		if _, hay := c.funciones[nombre]; hay {
			return nuevoError(`"`+nombre+`" es a la vez una funcion y una variable.`, 0,
				c.sitio+" un nombre es una cosa o la otra. Cambia uno de los dos.", ClaseNombre)
		}
		if _, hay := c.globales[nombre]; !hay {
			c.globales[nombre] = len(c.globales)
		}
	}
	return nil
}

// ordenados existe porque repartir los huecos en el orden de un mapa hacia
// que la misma fuente diera cada vez una imagen distinta.
func ordenados(nombres map[string]bool) []string {
	salida := make([]string, 0, len(nombres))
	for n := range nombres {
		salida = append(salida, n)
	}
	sort.Strings(salida)
	return salida
}

// recogerNombres junta los nombres que un bloque guarda, sin entrar en las
// funciones que haya dentro.
func recogerNombres(bloque []Instruccion, guardados, compartidos map[string]bool) {
	for _, ins := range bloque {
		switch x := ins.(type) {
		case *InsGuarda:
			if n, es := x.Objetivo.(*ExNombre); es {
				guardados[clave(n.Nombre)] = true
			}
		case *InsComparte:
			for _, n := range x.Nombres {
				compartidos[clave(n)] = true
			}
		case *InsSi:
			recogerNombres(x.Cuerpo, guardados, compartidos)
			recogerNombres(x.Sino, guardados, compartidos)
		case *InsMientras:
			recogerNombres(x.Cuerpo, guardados, compartidos)
		case *InsRepite:
			recogerNombres(x.Cuerpo, guardados, compartidos)
		case *InsCuenta:
			guardados[clave(x.Nombre)] = true
			recogerNombres(x.Cuerpo, guardados, compartidos)
		case *InsRecorre:
			guardados[clave(x.Nombre)] = true
			recogerNombres(x.Cuerpo, guardados, compartidos)
		}
	}
}

// Funciones

// Marco de una funcion, desde rbp:
//
//	rbp+16 ...  los parametros, el ultimo el mas cerca
//	rbp+8       la vuelta
//	rbp         el rbp de quien llamo
//	rbp-16 ...  las variables locales y los huecos de los bucles
//
// Cada hueco son 16 bytes: la etiqueta y, 8 bytes mas arriba, el dato.
func (c *compiladorNucleo) empezarFuncion() {
	c.locales = map[string]int32{}
	c.huecos = 0
	c.bucles = nil
	c.pendientes = nil
	c.yaAvisado = map[string]etiqueta{}
	c.salida = c.e.nueva()
	c.arriba = false
	e := c.e

	e.push(rbp)
	e.mov(rbp, rsp)
	// Sin esto, una funcion que se llama a si misma sin parar bajaria la
	// pila hasta pisar las tablas de paginas, y el procesador se reiniciaria
	// sin decir nada.
	// El suelo esta en memoria porque cambia: quien atiende una interrupcion
	// corre en otra pila.
	e.leeAbs(rcx, "suelo")
	e.cmp(rsp, rcx)
	e.jcc(siDebajo, c.pilaRota)

	e.bytes(0x48, 0x81, 0xEC) // sub rsp, tamaño del marco
	c.marco[0] = len(e.b)
	e.d32(0)
	// Las variables empiezan valiendo nada (etiqueta 0), no lo que hubiera
	// en la pila.
	e.mov(rdi, rsp)
	e.bytes(0x48, 0xC7, 0xC1) // mov rcx, palabras del marco
	c.marco[1] = len(e.b)
	e.d32(0)
	e.movImm(rax, 0)
	e.bytes(0xF3, 0x48, 0xAB) // rep stosq
}

func (c *compiladorNucleo) terminarFuncion() {
	e := c.e
	e.movImm(rax, etiquetaNada)
	e.movImm(rdx, 0)
	e.aqui(c.salida)
	e.mov(rsp, rbp)
	e.pop(rbp)
	e.ret()

	binary.LittleEndian.PutUint32(e.b[c.marco[0]:], uint32(16*c.huecos))
	binary.LittleEndian.PutUint32(e.b[c.marco[1]:], uint32(2*c.huecos))

	for _, p := range c.pendientes {
		e.aqui(p.sitio)
		if p.deRutina {
			e.movSimbolo(rcx, c.texto(p.donde), 0)
			e.jmp(c.rtAviso)
			continue
		}
		c.llamarPanico(p.mensaje, p.donde, p.pista)
	}
}

func (c *compiladorNucleo) funcion(f *funcionNucleo) *ErrorFal {
	c.e.aqui(f.entrada)
	c.empezarFuncion()
	for i, p := range f.params {
		c.locales[p] = int32(16 + 16*(len(f.params)-1-i))
	}
	guardados := map[string]bool{}
	compartidos := map[string]bool{}
	recogerNombres(f.cuerpo, guardados, compartidos)
	for _, nombre := range ordenados(guardados) {
		if _, esParam := c.locales[nombre]; esParam || compartidos[nombre] {
			continue
		}
		if _, hay := c.funciones[nombre]; hay {
			return nuevoError(`"`+nombre+`" ya es el nombre de una funcion.`, f.linea,
				"Usa otro nombre para la variable.", ClaseNombre)
		}
		c.locales[nombre] = c.hueco()
	}
	if err := c.bloque(f.cuerpo); err != nil {
		return err
	}
	c.terminarFuncion()
	return nil
}

func (c *compiladorNucleo) hueco() int32 {
	c.huecos++
	return int32(-16 * c.huecos)
}

// Los avisos

// panico devuelve a donde saltar para reventar con este mensaje. El texto
// se arma aqui, al compilar, con la linea del programa dentro: en la
// maquina no hay archivo fuente que consultar.
func (c *compiladorNucleo) panico(linea int, mensaje, pista string) etiqueta {
	donde := c.donde(linea)
	if c.programa {
		pista = "" // un programa que revienta solo dice la linea
	}
	llave := mensaje + "\x00" + donde + "\x00" + pista
	if l, hay := c.yaAvisado[llave]; hay {
		return l
	}
	l := c.e.nueva()
	c.yaAvisado[llave] = l
	c.pendientes = append(c.pendientes, panicoPendiente{l, mensaje, donde, pista, false})
	return l
}

// siFalla revienta si una rutina comun ha dejado en rax, en negativo, el
// numero de uno de avisosDeRutina. Antes cada sitio llevaba escritos todos los que podian pasar, y
// eso era la mitad de lo que ocupaba un programa.
func (c *compiladorNucleo) siFalla(linea int) {
	donde := c.donde(linea)
	l, hay := c.yaAvisado[donde]
	if !hay {
		l = c.e.nueva()
		c.yaAvisado[donde] = l
		c.pendientes = append(c.pendientes, panicoPendiente{l, "", donde, "", true})
	}
	c.e.cmpImm(rax, 0)
	c.e.jcc(siMenor, l)
}

func (c *compiladorNucleo) llamarPanico(mensaje, donde, pista string) {
	e := c.e
	e.movSimbolo(rdx, c.texto(mensaje), 0)
	e.movSimbolo(rcx, c.texto(donde), 0)
	e.movSimbolo(rbx, c.texto(pista), 0)
	e.jmp(c.rtPanico)
}

// exige revienta si la etiqueta que hay en r no es la esperada.
func (c *compiladorNucleo) exige(r, etiq, linea int, mensaje, pista string) {
	c.e.cmpImm(r, int32(etiq))
	c.e.jcc(siDistinto, c.panico(linea, mensaje, pista))
}

func (c *compiladorNucleo) texto(t string) string {
	if s, hay := c.textos[t]; hay {
		return s
	}
	s := "texto:" + itoa(len(c.textos))
	c.textos[t] = s
	return s
}

func noHayTodavia(que string, linea int) *ErrorFal {
	return nuevoError("En el nucleo todavia no hay "+que+".", linea,
		"El nucleo compila un Fal mas pequeño: numeros enteros, textos, verdadero y falso, "+
			"regiones de memoria y funciones. Lo que falta lo ira escribiendo el propio sistema.",
		ClaseSintaxis)
}
