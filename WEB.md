# Fal para una página web

`fal --web` convierte un programa de Fal en WebAssembly, que el navegador
traduce a código máquina. Es para lo que necesita velocidad de verdad: un juego,
un ajedrez, una simulación. En una prueba de piezas recorriendo un tablero va
unas 800 veces más rápido que el intérprete del playground.

```
fal --web dados.fal
```

Deja al lado `dados.wasm` y `abrefal.js`, que es quien lo abre. No hace falta
instalar nada más.

## Un ejemplo

`dados.fal`:

```
semilla es 1

funcion siembra con n
    comparte semilla
    semilla es n resto 2147483647
fin

funcion tira
    comparte semilla
    semilla es semilla por 48271 resto 2147483647
    devuelve semilla resto 6 mas 1
fin

ofrece con siembra y tira
```

Y la página:

```html
<script src="abrefal.js"></script>
<script type="module">
  const dados = await abreFal("dados.wasm");
  dados.siembra(Date.now());
  document.body.append(dados.tira());
</script>
```

El navegador no abre un `.wasm` con doble clic: hace falta un servidor, aunque
sea en tu ordenador.

## Hablar con la página

`ofrece` dice qué funciones puede llamar la página. Va arriba del todo, y lo que
no se ofrece no se ve desde fuera.

- **A Fal** le llegan números enteros y `true` o `false`.
- **De Fal** vuelven números, `true` o `false`, textos, y `null` si la función no
  devuelve nada. Un número que JavaScript no sabe guardar exacto vuelve como
  `BigInt`.
- **`escribe`** va a la consola del navegador. Para ponerlo en otro sitio:
  `abreFal("dados.wasm", { escribe: (t) => ... })`.
- **Si algo revienta**, la llamada lanza un error que dice la línea y la pista. El
  programa queda parado, y hay que volver a abrirlo.

Una cuenta larga deja la página quieta mientras dura. Para eso están los
[workers](https://developer.mozilla.org/es/docs/Web/API/Web_Workers_API), y
`abrefal.js` también funciona dentro de uno, con `importScripts`.

## Qué hay

El mismo Fal pequeño que en [el núcleo](NUCLEO.md): números enteros de 64 bits,
textos escritos en el programa, `verdadero`, `falso`, `nada`, regiones,
funciones, `usa` y los bucles de siempre. Además:

| Escribes | Hace |
|---|---|
| `reserva con cuantos` | pide sitio para esos números, todos a cero |
| `reserva con cuantos y ancho` | lo mismo con elementos de 1, 2, 4 u 8 bytes |
| `elemento i de r`, `elemento i de r es v` | lee y escribe; se cuenta desde el 1, y `menos 1` es el último |
| `largo de x` | cuántos elementos tiene una región o un texto |
| `cociente con a y b` | la división entera |
| `milisegundos` | un reloj para medir lo que tarda algo |
| `ofrece con f y g` | las funciones que ve la página |
| `suma_cuadruple`, `producto_cuadruple`, `o_exclusivo_cuadruple`, `gira_cuadruple`, `mitad_baja`, `mitad_alta` | las cuentas con bits, como en el núcleo |

Los elementos de 1, 2 y 4 bytes no guardan negativos. Los de 8, sí.

## Lo que no cubre

- **No es Fal entero.** No hay listas, decimales, tipos, `intenta` ni textos que
  se junten. Todo eso pide y suelta memoria mientras el programa corre, y aquí la
  memoria solo se pide. Si tu programa los usa, el playground lo ejecuta igual,
  más despacio.
- **Lo que se reserva no se devuelve.** Reserva al empezar, no dentro de un bucle.
- **Los textos van por bytes.** `largo de "ñu"` es 3, porque la ñ ocupa dos.
- **No toca la página.** Ni botones ni dibujos: Fal echa las cuentas y JavaScript
  las enseña.
- **Las comprobaciones cuestan.** Cada suma mira si se sale y cada `elemento`, si
  existe. En la misma prueba, JavaScript escrito a mano va unas 4 veces más rápido.
