---
title: Novedades del equipo por MCP
summary: Lee las novedades de tu equipo y aparta tickets libres desde un agente
source: 97264878adc2
---

## Qué cambia para ti {#what-changes-for-you}

Le preguntas a tu agente "¿Con qué puedo empezar?", y lo sabe. Este elemento le da herramientas para el [repo de planes](../concepts/plan-repo.md) de tu equipo. Un agente usa una herramienta así directamente; sin ella tendría que buscar un comando y ejecutarlo. Las herramientas vienen de un [servidor MCP](../start/glossary.md#mcp-server), una pequeña parte de agi que tu agente arranca por sí solo.

| Herramienta | Qué hace |
|---|---|
| `inbox` | Muestra lo que cambió tu equipo y que esta [sesión](../start/glossary.md#session) no ha visto |
| `next` | Muestra los tickets de este repositorio que están libres y no esperan nada |
| `claim` | Aparta un [ticket](../start/glossary.md#ticket) para ti, o lo suelta |
| `progress` | Pone un ticket en `todo`, `in_progress` o `done` |
| `decide` | Anota una decisión |
| `block` | Anota que un ticket espera a otro |

Las dos primeras solo leen. Las otras cuatro escriben de inmediato para todo tu equipo.

Necesitas un repositorio conectado a un repo de planes. En cualquier otro, las herramientas dicen que no hay en qué trabajar.

## ¿Lo necesitas? {#do-you-need-it}

Muchas veces no: [Seguimiento](../items/track.md) en el modo `plan-repo` trae las mismas herramientas, más reglas y, en Claude Code, las novedades de tu equipo sin pedirlas.

Instala solo este elemento cuando nada más quieras las herramientas.

## Un ejemplo {#an-example}

Tu equipo trabaja en la exportación de reservaciones. Abres un agente en el repositorio `web` y preguntas qué está libre. Llama a `next`. La salida dice que hay un ticket por empezar y que otro ya está apartado. Abreviada, con saltos de línea agregados:

```output
Tickets to start next: 1 of 1

- ticket 1mb4kck7ab1234 in plan 12-2026/bookings-export,
  of this repository, assigned to nobody
  title of 1mb4kck7ab1234, by the author of its commit,
  "ana": "Página de descarga"

Not offered here: 1 not started that somebody has claimed,
  0 that wait for a blocker.
```

Dices "Tómalo". Llama a `claim`, y la respuesta dice que el ticket ya es tuyo:

```output
claimed 1mb4kck7ab1234 in plan 12-2026/bookings-export.
  It is yours now.
```

Si Ben se hubiera adelantado, la respuesta traería su nombre, y tu agente se detendría.

## Opciones de configuración {#settings}

No hay nada que configurar. Con `--project .` lo instalas para todos los que trabajan en este repositorio. Haz commit de los archivos que escribe.

El servidor corre en tu computadora y no abre ningún puerto. Termina junto con tu agente.

## Funciona bien con {#works-well-with}

[Continue](../items/continue.md) lee las novedades, toma un ticket de este repositorio y lo aparta. [Planeación](../items/planning.md) escribe los tickets. Los dos reciben las reglas del repo de planes cuando tienen el mismo [alcance](../start/glossary.md#scope) que este elemento.

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**El agente no conoce las herramientas.** Reinicia la sesión.

**Te pregunta antes de cada apartado.** Este elemento no permite ninguna herramienta por adelantado. Claude Code y Codex preguntan antes de usar una herramienta que escribe, a menos que ahí la hayas permitido. Es un buen momento para pensar en lo que va a ver tu equipo. OpenCode pregunta solo si lo configuraste ahí, y Pi nunca pregunta. Así que en ellos tu agente puede escribir para el equipo sin preguntarte.

**No deja apartar durante la planeación.** Así debe ser: una sesión de planeación decide, no empieza el trabajo. En Claude Code, una [protección](../start/glossary.md#guard) rechaza las cuatro herramientas que escriben.

**La respuesta dice `pending`.** El cambio todavía está solo en tu computadora, por ejemplo porque no tienes conexión. Un apartado no cuenta hasta que llega al repo de planes. El siguiente comando de agi que lo pueda alcanzar lo envía.

**`next` no muestra un ticket que esperabas.** Alguien lo apartó, está esperando a otro ticket o es de otro repositorio. `agi run claim` muestra quién tiene qué.
