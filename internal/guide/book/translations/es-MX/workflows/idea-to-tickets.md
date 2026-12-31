---
title: De la idea a los tickets
summary: Convierte una idea en tickets que alguien puede construir
source: c2967f7d6f40
---

Un agente que arranca con una idea vaga rellena los huecos con suposiciones, y tú las descubres en el código terminado. Aquí el agente pregunta primero y escribe los tickets antes de que alguien escriba código.

## Cuándo usarlo {#when-to-use-it}

Úsalo cuando sabes a qué quieres llegar, pero todavía no cada detalle, o cuando el trabajo es demasiado grande para un solo pull request.

Sáltatelo si el cambio se puede describir por completo en una o dos frases, como un error de dedo o una etiqueta nueva. Pídeselo directamente a tu agente. Si antes otras personas tienen que estar de acuerdo con una especificación escrita, empieza con [De las solicitudes a los sprints](../workflows/requests-to-sprints.md).

## Quién hace qué {#who-does-what}

![Tú empiezas, respondes y apruebas; el agente busca, pregunta, revisa y escribe](idea-to-tickets.svg)

1. **Tú** escribes `/planning` y tu idea (`$planning` en Codex).
2. **El agente** busca lo que el código le puede decir, por ejemplo dónde se guardan las reservaciones.
3. **El agente** pregunta lo que solo tú puedes decidir, máximo cuatro preguntas a la vez. Cada una trae una respuesta recomendada.
4. **Tú** respondes. Si te saltas una pregunta, el agente toma su propia recomendación y anota que tú no la elegiste.
5. **El agente** revisa el plan en busca de huecos y riesgos. Lo que encuentra te llega como preguntas nuevas.
6. **El agente** redacta los tickets, le pide a otro agente que los revise y te muestra el plan.
7. **Tú** lo lees y corriges lo que esté mal. Después abres una sesión nueva para construir.

Las respuestas y los tickets se guardan en la carpeta `.plans` de tu repositorio, o en el [repo de planes](../concepts/plan-repo.md) de tu equipo, así que la sesión nueva los puede leer. Si llevas el trabajo en Kaneo, un tablero web, los tickets van ahí. Consulta [Seguimiento](../items/track.md).

## Un ejemplo {#an-example}

Tu app les muestra a los miembros sus reservaciones, y ellos piden una copia. Escribes:

```text
/planning Deja que los miembros exporten sus reservaciones
```

El agente ve que todavía no hay ninguna exportación y pregunta:

```text
1. ¿Qué formato? Recomiendo CSV: los miembros lo pueden abrir en una hoja de cálculo.
2. ¿Quién puede exportar? Recomiendo que solo el miembro: las reservaciones son datos personales.
```

Estás de acuerdo con las dos. Ahora la idea es un ticket:

| Parte | Texto |
|---|---|
| Título | Exportar las reservaciones como CSV |
| Resultado | Un miembro descarga sus reservaciones |
| Criterio de terminado | Una prueba muestra solo las filas de ese miembro |
| Tamaño | `P3` |
| Toca | `src/bookings/export.ts`, `src/bookings/export.test.ts` |

*Criterio de terminado* es la comprobación que da por acabado el trabajo. *Tamaño* va de `P1`, pequeño, a `P5`; lo que sea más grande se divide. *Toca* dice qué archivos va a cambiar el ticket, y eso importa cuando [construyes en olas paralelas](../workflows/parallel-waves.md).

El informe termina con el comando para la sesión nueva. Para construir un ticket, escribe `/continue` y su id. Para ver todos los tickets y su estado, ejecuta esto en una terminal:

```sh
agi run plan progress
```

## Errores comunes {#usual-mistakes}

- **Aceptas todas las recomendaciones sin leerlas.** El agente conoce tu código, no a tus miembros. Antes de construir, lee la lista de decisiones que tomó con su propia recomendación.
- **Pides el código en la misma sesión.** La planeación no cambia código. En Claude Code, una [protección](../concepts/guards.md) rechaza en esa sesión las ediciones fuera de `.plans`. Mejor abre una sesión nueva.
- **Dejas pasar un criterio de terminado vago.** Nadie puede comprobar que "la exportación funciona bien". Pide una comprobación, como "una prueba muestra solo las filas de ese miembro".
- **Planeas un cambio diminuto.** Entonces las preguntas y las revisiones cuestan más que el cambio. Pide el cambio directamente.

## Instálalo {#install-it}

```sh
agi install planning
agi install continue
```

[Planeación](../items/planning.md) escribe los tickets, y [Continue](../items/continue.md) los construye. El segundo lo puedes instalar después. Reinicia las sesiones que ya estén abiertas para que carguen los elementos nuevos.
