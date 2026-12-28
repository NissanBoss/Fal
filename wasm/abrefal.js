// Abre un programa compilado con "fal --web":
//
//   const ajedrez = await abreFal("ajedrez.wasm")
//   ajedrez.juega(12, 28)
//
// Da las funciones que el programa ofrece. Lo que escribe va a la consola,
// o a quien le pases:   abreFal("ajedrez.wasm", { escribe: t => ... })

(() => {
  const NADA = 0, NUMERO = 1, BOOLEANO = 2, TEXTO = 3;

  function porLineas() {
    let linea = "";
    return (trozo) => {
      const partes = (linea + trozo).split("\n");
      linea = partes.pop();
      for (const p of partes) console.log(p);
    };
  }

  async function bytesDe(origen) {
    if (typeof origen !== "string") return origen;
    const respuesta = await fetch(origen);
    if (!respuesta.ok) throw new Error(`No pude bajar ${origen} (${respuesta.status}).`);
    return respuesta.arrayBuffer();
  }

  globalThis.abreFal = async (origen, { escribe = porLineas() } = {}) => {
    let memoria;
    let roto = false;

    const texto = (dato) => {
      const largo = Number(BigInt.asUintN(64, dato) >> 32n);
      const donde = Number(dato & 0xfffffffcn) * 2;
      return new TextDecoder().decode(new Uint8Array(memoria.buffer, donde, largo));
    };

    const enseña = (etiqueta, dato) => {
      switch (etiqueta) {
        case NADA: return "nada";
        case NUMERO: return dato.toString();
        case BOOLEANO: return dato ? "verdadero" : "falso";
        case TEXTO: return texto(dato);
      }
      return `una region de ${dato >> 32n} elementos`;
    };

    const { instance } = await WebAssembly.instantiate(await bytesDe(origen), {
      fal: {
        escribe: (etiqueta, dato, salto) => escribe(enseña(etiqueta, dato) + (salto ? "\n" : "")),
        revienta: (etiqueta, dato, donde, pista) => {
          const error = new Error(`${enseña(etiqueta, dato)}\n\n${texto(donde)}`);
          error.name = "ErrorFal";
          if (texto(pista)) error.message += `\n\nPista: ${texto(pista)}`;
          throw error;
        },
        milisegundos: () => BigInt(Math.floor(performance.now())),
      },
    });
    memoria = instance.exports[" memoria"];

    // Lo que revienta a medias deja las variables a medias, y seguir jugando
    // con ellas daria fallos que no se entienden.
    const llama = (funcion, datos) => {
      if (roto) throw new Error("El programa ya habia reventado. Vuelve a abrirlo.");
      try {
        return funcion(...datos);
      } catch (error) {
        roto = true;
        if (error instanceof RangeError) {
          throw new Error("Una funcion se llama a si misma demasiadas veces.", { cause: error });
        }
        throw error;
      }
    };

    const haciaFal = (valor) => {
      if (typeof valor === "boolean") return [BOOLEANO, valor ? 1n : 0n];
      const cabe = typeof valor === "bigint" ? BigInt.asIntN(64, valor) === valor : Number.isSafeInteger(valor);
      if (!cabe) throw new TypeError(`A Fal solo le llegan numeros enteros y si o no, y esto es ${valor}.`);
      return [NUMERO, BigInt(valor)];
    };

    const desdeFal = ([etiqueta, dato]) => {
      switch (etiqueta) {
        case NADA: return null;
        case NUMERO: return Number.isSafeInteger(Number(dato)) ? Number(dato) : dato;
        case BOOLEANO: return dato === 1n;
      }
      return enseña(etiqueta, dato);
    };

    llama(instance.exports[" programa"], []);

    const programa = {};
    for (const [nombre, funcion] of Object.entries(instance.exports)) {
      if (nombre.startsWith(" ")) continue;
      programa[nombre] = (...datos) => {
        if (datos.length * 2 !== funcion.length) {
          throw new TypeError(`"${nombre}" necesita ${funcion.length / 2} datos y le das ${datos.length}.`);
        }
        return desdeFal(llama(funcion, datos.flatMap(haciaFal)));
      };
    }
    return programa;
  };
})();
