---
title: Sprints
summary: Planea un sprint con especificaciones listas, revisa su avance y ciérralo
source: f0c56f3ed55b
---

## Qué cambia para ti {#what-changes-for-you}

Tienes `/sprint`; en Codex escribes `$sprint`. Planea un [sprint](../start/glossary.md#sprint) y le da seguimiento de tres formas:

| Tú escribes | Qué pasa |
|---|---|
| `/sprint plan` | Eliges [PRD](../start/glossary.md#prd) que estén listos. agi crea la página del sprint y agrega los tickets. |
| `/sprint status` | Ves los puntos terminados y en curso. No se escribe nada. |
| `/sprint close` | La página recibe el resultado, y los PRD terminados quedan como entregados. |

agi cuenta los puntos a partir de los [tickets](../start/glossary.md#ticket): un ticket de tamaño P3 tiene 3 puntos. El agente nunca los suma por su cuenta.

Necesitas un [repo de planes](../concepts/plan-repo.md), igual que para los [PRD](../items/prd.md). La página del sprint y el roadmap viven ahí, los dos en español, y agi sube cada cambio para que tu equipo lo pueda leer.

## Un ejemplo {#an-example}

El PRD de la exportación de reservaciones está listo, con dos tickets abiertos: el botón (P2) y el archivo (P3).

Escribes `/sprint plan`. Pregunta cuántos puntos puede hacer tu equipo, y dices que 10. La exportación ocupa 5.

Una semana después, `/sprint status` te dice que hay 2 puntos terminados y 3 en curso, junto a los 10 que puede hacer tu equipo.

`/sprint close` anota los puntos terminados como la velocidad: lo que tu equipo de verdad terminó.

Mientras no haya tres sprints cerrados, tú dices cuántos puntos caben. Después, agi toma la velocidad promedio de los últimos tres.

## A mano {#by-hand}

El agente usa comandos que también puedes ejecutar tú:

| Comando | Qué hace |
|---|---|
| `agi run sprint backlog` | Muestra los tickets abiertos y en qué sprint está cada uno |
| `agi run sprint take sprint-2026-01 <ticket>` | Mete un ticket al sprint |
| `agi run sprint drop <ticket>` | Lo vuelve a sacar |
| `agi run sprint tally` | Suma los puntos del sprint abierto |

`/sprint` pregunta y explica, así que úsalo para planear. Los comandos son más rápidos para un cambio pequeño.

## Opciones de configuración {#settings}

El elemento no tiene ninguna. Un sprint dura 14 días. Para cambiarlo para todo el equipo, define `sprintDays` en el archivo `plan-repo.json`, [en una copia que clonas tú](../concepts/plan-repo.md#settings-of-the-team).

## Funciona bien con {#works-well-with}

[PRD](../items/prd.md) escribe las especificaciones que elige un sprint, [Planeación](../items/planning.md) las divide en tickets y [Continue](../items/continue.md) los construye. Consulta [De las solicitudes a los sprints](../workflows/requests-to-sprints.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**"is not connected to a plan repo".** El repositorio no está conectado a un repo de planes, así que conéctalo primero. [Configúralo](../concepts/plan-repo.md#set-it-up) muestra cómo. Las páginas de sprint de un agi anterior se quedan donde están hasta que las copies con `agi run plan move --pages`.

**Un ticket no cuenta.** Puede que esté solo en otro tablero, como Kaneo, o en un plan fuera del repo de planes. O nadie lo metió al sprint, que es lo que hace `/sprint plan`.

**Un ticket terminado cuenta como en curso.** Se terminó después del último día del sprint. El informe dice que llegó tarde.

**La sesión no quiere cambiar otros archivos.** En Claude Code, una [protección](../start/glossary.md#guard) solo deja que una sesión de `/sprint` cambie páginas de sprint, el roadmap y PRD. Inicia una sesión nueva para otro trabajo.
