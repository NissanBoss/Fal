// Fal no reproduce una animación: cada pieza cuelga de un muelle, y por eso
// responde a por dónde le pasa el cursor o el dedo y a qué velocidad.

const PASADA = 1.2;
const CUELLO = 212;
const SACUDIDA = 0.5;
const CIERRE = 3.1;
// un toque de nada también tiene que verse
const TOQUE = 0.5;
// lo que mide la flecha de Windows al lado de la nuestra: por ahí se cambia una por otra
const NATURAL = 0.62;

const TINTAS = ["#d9523f", "#e0664a", "#c8402f"];
const PELUSAS = ["#7f97b8", "#a5b8d2", "#dd8150"];
const CORAZON = "M0,14 C-22,-2 -18,-20 -7,-20 C-2,-20 0,-16 0,-13 C0,-16 2,-20 7,-20 C18,-20 22,-2 0,14 Z";
const FLECHA = '<svg viewBox="-6.5 -6.5 78 117" width="24" height="36"><path d="M0,0 V86 L20,67 L34,99 L47,93 L33,62 H61 Z" fill="#fff" stroke="#2a2324" stroke-width="7" stroke-linejoin="round"/></svg>';
const PELUSA = "M0,-13 C8,-7 7,7 0,13 C-5,6 -6,-6 0,-13 Z";

const entre = (v, a, b) => Math.min(Math.max(v, a), b);
const azar = (a, b) => a + Math.random() * (b - a);
const cerca = (d, ancho) => Math.exp(-((d / ancho) ** 2));

function muelle(fuerza, freno, x = 0) {
  return {
    x, v: 0,
    hacia(meta, dt) {
      this.v += ((meta - this.x) * fuerza - this.v * freno) * dt;
      this.x += this.v * dt;
      return this.x;
    },
  };
}

function gira(pieza, grados, x = 0, y = 0, ancho = 1, alto = ancho) {
  pieza.setAttribute("transform",
    `translate(${x.toFixed(2)} ${y.toFixed(2)}) rotate(${grados.toFixed(2)}) scale(${ancho.toFixed(3)} ${alto.toFixed(3)})`);
}

export function despertar(fal, quieto) {
  const una = clase => fal.querySelector("." + clase);
  const todas = clase => [...fal.querySelectorAll("." + clase)];
  const testa = una("testa"), cuerpo = una("cuerpo"), cola = una("cola");
  const saludo = una("saludo"), plegada = una("plegada");
  const ojos = una("ojos"), guinos = una("guinos"), boca = una("boca"), mueca = una("mueca");
  const suelto = una("suelto");
  const flecha = document.createElement("div");
  flecha.className = "flecha-fal";
  flecha.innerHTML = FLECHA;
  document.body.append(flecha);
  const patas = todas("pata"), rubores = todas("rubor"), parpados = todas("parpado"), brillos = todas("brillo");
  // de derecha a izquierda, como están dibujadas
  const copete = todas("copete").map((pieza, i) => ({
    pieza, x: [212, 190][i], dobla: muelle(240, 9), aplasta: muelle(300, 14),
  }));

  const m = {
    giro: muelle(150, 13), x: muelle(150, 15), y: muelle(170, 14),
    ladeo: muelle(170, 11), ancho: muelle(190, 12),
    cola: muelle(90, 8), plegada: muelle(200, 12),
    ala: muelle(95, 13), parpado: muelle(260, 30), guino: muelle(420, 22),
    boca: muelle(320, 20, 1), rubor: muelle(60, 12), barriga: muelle(120, 20),
    mirax: muelle(170, 20), miray: muelle(170, 20),
    vaiven: muelle(60, 14), flecha: muelle(220, 18), talla: muelle(105, 18.5),
  };

  const mano = { x: 206, y: 66 };
  let antes = { x: 206, y: 66 };
  let velocidad = 0;
  let encima = false, conRaton = false, conDedo = false, aLaVista = false, relevo = false;
  const raton = { x: 0, y: 0 };
  let ahora = 0, reloj = 0, cuadro = 0;
  let empieza = -9, hasta = -9, movido = -9, corazones = 0, soltadas = true, orilla = 1;
  let volando = [];

  function suelta(dibujo, tintas, x, y, mas) {
    if (volando.length > 16) return;
    const pieza = document.createElementNS("http://www.w3.org/2000/svg", "path");
    pieza.setAttribute("d", dibujo);
    pieza.setAttribute("fill", tintas[Math.floor(Math.random() * tintas.length)]);
    suelto.append(pieza);
    volando.push({ pieza, x, y, nace: ahora, onda: azar(0, 6), giro: azar(-16, 16), ...mas });
  }

  function vuelan(dt) {
    volando = volando.filter(c => {
      const edad = (ahora - c.nace) / c.dura;
      if (edad >= 1) {
        c.pieza.remove();
        return false;
      }
      c.x += c.vx * dt;
      c.y += c.vy * dt;
      c.vx *= 1 - 1.6 * dt;
      c.vy += c.cae * dt;
      const brota = Math.min(edad * 6, 1);
      const talla = c.talla * brota * (1 + 0.35 * Math.sin(brota * Math.PI));
      gira(c.pieza, c.giro + Math.sin(ahora * 3.2 + c.onda) * 14, c.x + Math.sin(ahora * 3.2 + c.onda) * 6, c.y, talla);
      c.pieza.setAttribute("opacity", entre((1 - edad) * 2.6, 0, 1).toFixed(2));
      return true;
    });
  }

  function apunta(px, py, mimo, dt) {
    const caja = fal.getBoundingClientRect();
    const vista = fal.viewBox.baseVal;
    const k = caja.width / vista.width;
    const x = conRaton ? raton.x + (px - mano.x) * k : caja.left + (px - vista.x) * k;
    const y = conRaton ? raton.y + (py - mano.y) * k : caja.top + (py - vista.y) * k;
    const minima = conRaton ? NATURAL : 0;
    const grande = conRaton ? encima : mimo;
    const talla = m.talla.hacia(grande ? 1 : minima, dt);
    const tumba = m.flecha.hacia(mimo && grande ? entre(-velocidad * 0.05, -17, 17) : 0, dt);
    flecha.style.transform = `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px) rotate(${tumba.toFixed(1)}deg) scale(${talla.toFixed(3)})`;
    if (aLaVista && !relevo && !grande && talla - minima < 0.015 && Math.abs(tumba) < 2 && Math.abs(px - mano.x) * k < 1.5) {
      if (conRaton) devuelve();
      else ensenar(false);
    }
  }

  function ensenar(si) {
    aLaVista = si;
    relevo = false;
    flecha.style.visibility = si ? "visible" : "hidden";
    document.documentElement.classList.toggle("sin-cursor", si && conRaton);
    if (!si) document.removeEventListener("pointermove", persigue);
  }

  // con el ratón quieto el navegador no repinta su cursor aunque se lo pidas, y al quitar la nuestra
  // no quedaba ninguna: se queda hasta que el ratón se mueva, que es cuando vuelve la de verdad
  function devuelve() {
    relevo = true;
    document.documentElement.classList.remove("sin-cursor");
  }

  function persigue(e) {
    sigue(e);
    if (relevo) requestAnimationFrame(() => relevo && ensenar(false));
  }

  function aparece() {
    if (!aLaVista) {
      m.talla.x = conRaton ? NATURAL : 0;
      m.talla.v = m.flecha.x = m.flecha.v = 0;
    }
    if (aLaVista && !relevo) return;
    ensenar(true);
    // el primer fotograma puede llegar sin pintar nada, y la flecha salía un instante donde se fue la última vez
    apunta(mano.x, mano.y, false, 0);
  }

  function pinta(dt) {
    const s = Math.sin;
    const mimo = ahora < hasta;
    const pasado = ahora - hasta;
    const sacude = !mimo && pasado < SACUDIDA ? 1 - pasado / SACUDIDA : 0;

    // quien no mueve el ratón, y quien toca con el dedo, también ve pasar la caricia
    const solo = m.vaiven.hacia(mimo && ahora - movido > 0.22 && hasta - ahora > 0.25 ? 1 : 0, dt);
    const fase = (ahora - empieza) * 2 * Math.PI / PASADA;
    const px = mano.x - 44 * s(fase) * solo;
    const py = mano.y + (7 - 7 * Math.cos(fase * 2)) * 0.6 * solo;
    velocidad += ((px - antes.x) / dt - velocidad) * Math.min(dt * 18, 1);
    antes = { x: px, y: py };
    apunta(px, py, mimo, dt);

    const barriga = m.barriga.hacia(mimo && mano.y > CUELLO ? 1 : 0, dt);
    const mimos = mimo ? 1 - entre(barriga, 0, 1) : 0;
    const risa = mimo ? entre(barriga, 0, 1) : 0;
    const lado = entre((px - 206) / 105, -1.2, 1.2);
    const mira = !mimo && encima && pasado > SACUDIDA;

    const giro = m.giro.hacia(mimos * lado * 13 - risa * 5 + (mira ? lado * 4 : 0), dt)
      + risa * s(ahora * 23) * 2.6 + sacude * s(pasado * 46) * 10 + mimos * m.parpado.x * s(ahora * 150) * 0.35;
    const aprieta = mimos * cerca(px - 206, 110) * cerca(Math.min(py - 60, 0) + Math.max(py - 130, 0), 60);
    gira(testa, giro,
      m.x.hacia(mimos * lado * 7, dt),
      m.y.hacia(aprieta * 8 - risa * 5, dt) + risa * s(ahora * 23 + 1) * 1.6,
      1 + aprieta * 0.018, 1 - aprieta * 0.03);

    for (const c of copete) {
      const roce = mimos * cerca(px - c.x, 46) * cerca(Math.max(py - 84, 0), 34);
      const dobla = c.dobla.hacia(roce * entre(velocidad * 0.3, -62, 62) - m.giro.v * 0.09 - sacude * s(pasado * 46 + 0.8) * 26, dt);
      gira(c.pieza, dobla, 0, 0, 1 + 0.1 * roce, c.aplasta.hacia(-0.5 * roce, dt) + 1);
    }

    const cerrado = m.parpado.hacia(mimo || (sacude && pasado > 0) ? 1 : 0, dt);
    const dormido = cerrado > 0.8;
    ojos.style.opacity = dormido ? 0 : 1;
    guinos.style.opacity = dormido ? 1 : 0;
    gira(guinos, 0, 0, 0, 1, 0.45 + 0.55 * m.guino.hacia(dormido ? 1 + risa * 0.18 : 0, dt));
    parpados.forEach((p, i) => p.setAttribute("transform", `translate(0 ${(-74 * (1 - entre(cerrado / 0.8, 0, 1))).toFixed(1)})`));
    const mx = m.mirax.hacia(mira ? entre((mano.x - 230) / 22, -6, 5) : 0, dt);
    const my = m.miray.hacia(mira ? entre((mano.y - 150) / 26, -4, 7) : 0, dt);
    brillos.forEach(b => b.setAttribute("transform", `translate(${mx.toFixed(2)} ${my.toFixed(2)})`));

    const abre = m.boca.hacia(mimos || sacude ? 0 : 1, dt);
    boca.style.opacity = abre > 0.35 ? 1 : 0;
    mueca.style.opacity = abre > 0.35 ? 0 : 1;
    gira(boca, 0, 0, 0, 0.75 + 0.25 * abre, abre * (1 + risa * 0.22 * s(ahora * 23)));
    const colores = m.rubor.hacia(mimo || sacude ? 1 : 0, dt);
    rubores.forEach(r => {
      gira(r, 0, 0, 0, 1 + 0.4 * colores);
      r.style.opacity = 1 + 0.5 * colores;
    });

    const hondo = mimos * cerrado * s(ahora * 3.4) * 0.012;
    const ancho = m.ancho.hacia(aprieta * 0.03 + risa * 0.02 + (sacude ? 0.05 : 0), dt);
    gira(cuerpo, m.ladeo.hacia(mimos * lado * 2.2, dt) + risa * s(ahora * 23 + 2) * 2.2 - sacude * s(pasado * 46) * 3, 0, 0, 1 + ancho, 1 - ancho + hondo);
    gira(plegada, m.plegada.hacia(mimos * cerrado * 3, dt) + risa * (5 + s(ahora * 27) * 5) + sacude * (4 + s(pasado * 60) * 6));
    gira(cola, m.cola.hacia(mimo ? s(ahora * (risa > 0.5 ? 13 : 6.5)) * 9 : 0, dt) + sacude * s(pasado * 52) * 6);

    // la patita se le va sola, como a un perro cuando le das con el sitio
    const patita = mimos && ahora - empieza > 0.7 ? Math.max(0, s(ahora * 30)) * m.parpado.x : 0;
    gira(patas[0], 0, 0, -risa * 9 * Math.max(0, s(ahora * 23)));
    gira(patas[1], -patita * 13 - risa * 5 * Math.max(0, -s(ahora * 23)), patita * 3, -patita * 8 - risa * 9 * Math.max(0, -s(ahora * 23)));

    const saluda = pasado > 0.95 && pasado < 2.75 ? s((pasado - 0.95) * 2 * Math.PI / 0.6) * 11 * Math.min((2.75 - pasado) * 3, 1) : 0;
    const baja = m.ala.hacia(mimo || pasado < SACUDIDA * 0.8 ? 1 : 0, dt);
    gira(saludo, baja * 150 + saluda, 0, 0, 1 - entre(baja, 0, 1.05) * 0.58);

    if (mimo && ahora > corazones) {
      corazones = ahora + azar(0.2, 0.42);
      // salen por fuera del cuerpo y alternando de lado, que delante de las plumas rojas no se ven
      orilla = -orilla;
      const borde = barriga > 0.5 ? azar(96, 118) : azar(52, 104);
      suelta(CORAZON, TINTAS, 206 + orilla * borde, barriga > 0.5 ? py - azar(10, 60) : azar(62, 104), {
        talla: azar(0.7, 1.3), vx: orilla * azar(12, 70), vy: azar(-78, -48), cae: -10, dura: azar(1.1, 1.6),
      });
    }
    if (sacude && !soltadas) {
      soltadas = true;
      for (const hacia of [-1, 1, -1, 1, 1]) {
        suelta(PELUSA, PELUSAS, 206 + hacia * azar(70, 100), azar(110, 260), {
          talla: azar(0.8, 1.2), vx: hacia * azar(60, 170), vy: azar(-80, -30), cae: 95, dura: azar(1.1, 1.7),
        });
      }
    }
    vuelan(dt);
    fal.classList.toggle("mimo", mimo);
  }

  function paso(t) {
    // al volver de otra pestaña el salto de tiempo sería enorme y los muelles saldrían disparados
    const dt = Math.min((t - reloj) / 1000, 0.05);
    reloj = t;
    if (dt > 0) {
      ahora += dt;
      if (conDedo) hasta = ahora + 1;
      pinta(dt);
    }
    cuadro = encima || (aLaVista && !relevo) || volando.length || ahora - hasta < CIERRE ? requestAnimationFrame(paso) : 0;
  }

  function anda() {
    if (cuadro || quieto) return;
    reloj = performance.now();
    cuadro = requestAnimationFrame(paso);
  }

  function empezar() {
    antes = { ...mano };
    velocidad = 0;
    empieza = ahora;
    hasta = ahora;
    corazones = ahora + 0.15;
  }

  function sitio(e) {
    const caja = fal.getBoundingClientRect();
    const vista = fal.viewBox.baseVal;
    mano.x = (e.clientX - caja.left) * vista.width / caja.width + vista.x;
    mano.y = (e.clientY - caja.top) * vista.width / caja.width + vista.y;
    sigue(e);
  }

  function sigue(e) {
    raton.x = e.clientX;
    raton.y = e.clientY;
  }

  // con el movimiento reducido no hay muelles que valgan: se queda en la pose y vuelve
  function pose() {
    ahora = 0;
    empieza = 0;
    movido = 9;
    corazones = 0;
    volando.forEach(c => c.pieza.remove());
    volando = [];
    for (let i = 0; i < 150; i++) {
      ahora += 1 / 60;
      pinta(1 / 60);
    }
  }

  // el dibujo trae a la vez los ojos abiertos y los cerrados, y es el primer pintado el que elige
  pinta(1 / 60);
  if (!quieto) fal.parentElement.classList.add("despierto");
  document.documentElement.addEventListener("pointerleave", () => conRaton && ensenar(false));

  return {
    acaricia(e) {
      // con el teclado el clic no trae sitio y la flecha va a la cabeza
      if (e.detail) sitio(e);
      else Object.assign(mano, { x: 206, y: 62 });
      if (quieto) {
        hasta = 9;
        pose();
        clearTimeout(cuadro);
        cuadro = setTimeout(() => { hasta = -9; pose(); }, 2600);
        return;
      }
      if (ahora >= hasta) empezar();
      hasta = Math.min(Math.max(hasta, ahora) + PASADA * (hasta > ahora ? 2 : 3), ahora + PASADA * 6);
      soltadas = false;
      if (!encima) conRaton = false;
      aparece();
      anda();
    },
    // con el dedo no hay flecha que enseñar: se acaricia donde se toca y mientras se toca
    toca(e) {
      sitio(e);
      if (quieto) {
        clearTimeout(cuadro);
        hasta = 9;
        pose();
        return;
      }
      if (aLaVista) ensenar(false);
      encima = conRaton = false;
      if (ahora >= hasta) empezar();
      conDedo = true;
      soltadas = false;
      anda();
    },
    arrastra(e) {
      if (!conDedo) return;
      sitio(e);
      movido = ahora;
    },
    suelta() {
      if (quieto) {
        cuadro = setTimeout(() => { hasta = -9; pose(); }, TOQUE * 1000);
        return;
      }
      conDedo = false;
      hasta = Math.max(ahora, empieza + TOQUE);
    },
    mueve(e) {
      if (quieto) return;
      sitio(e);
      encima = conRaton = true;
      document.removeEventListener("pointermove", persigue);
      aparece();
      if (ahora < hasta) {
        movido = ahora;
        hasta = Math.max(hasta, ahora + 1);
      }
      anda();
    },
    vete() {
      encima = false;
      hasta = Math.min(hasta, ahora + 0.3);
      if (aLaVista) document.addEventListener("pointermove", persigue);
    },
  };
}
