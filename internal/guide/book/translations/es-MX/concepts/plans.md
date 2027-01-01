---
title: Planes
summary: Las decisiones y los tickets, guardados dentro del propio repositorio
source: 7bbcf54d2a2f
---

Una conversación termina y se olvida. Un [plan](../start/glossary.md#plan) es la memoria fuera de ella. Guarda lo que pediste, los datos que se encontraron en el código, las decisiones y los [tickets](../start/glossary.md#ticket).

Una decisión guarda la pregunta, la respuesta y la razón. Un ticket guarda su criterio de terminado, su estado y su pull request. Cuando hacen falta, también tiene puntos, fecha límite, una persona, un sprint y el repositorio de código al que pertenece. Una [sesión](../start/glossary.md#session) nueva lee solo las pocas filas que necesita.

![Una sesión escribe el plan, otra posterior lo lee, y el chat se queda atrás](plans.svg)

## Cuándo usarlo {#when-to-use-one}

Usa un plan para varios tickets, varias sesiones o decisiones que siguen abiertas. Sáltatelo para un cambio pequeño y claro.

## Dónde está {#where-it-is}

Empiezas un plan con `/planning` (en Codex `$planning`). Su nombre es el mes y un nombre corto, como `12-2026/bookings-export`. Vive en la carpeta `.plans/12-2026/bookings-export` de tu repositorio.

Cada decisión, cada ticket y cada cambio de estado es su propio archivo JSON pequeño. Así, dos personas que trabajan en tickets distintos no cambian el mismo archivo, y git puede fusionar su trabajo.

La carpeta del plan también tiene `plan.sqlite`, una copia para consultas rápidas. git la ignora, y agi la vuelve a generar.

No edites los archivos JSON a mano. Pídele a tu agente que cambie el plan, para que agi revise el cambio.

La descripción larga de un plan, de una épica o de un ticket es un archivo Markdown junto a su archivo JSON. Ese sí lo puedes editar tú, con cualquier editor.

## Cada registro tiene un id {#every-record-has-an-id}

Cada ticket, épica, decisión, dato y hallazgo tiene un id corto, como `BOE-7K2MX`. Las tres letras son del plan y salen de su nombre. Puedes decir el id en voz alta, o escribirlo en un chat o en un pull request, y encontrar el registro más adelante:

```sh
agi run find BOE-7K2MX
```

```output
BOE-7K2MX  ticket  todo  Botón de exportar
  plan   12-2026/bookings-export (active), .plans
  file   .plans/12-2026/bookings-export/tickets/BOE-7K2MX.json
```

Busca en todos los planes del repositorio y del repo de planes del equipo. También funciona con minúsculas.

agi crea los ids y no repite ninguno. Un plan que hiciste con agi 0.37 o anterior conserva sus ids largos, y `find` también los conoce. Para abrir un plan con ids cortos, tu equipo necesita agi 0.38.0 o más reciente.

## Cómo compartirlo {#sharing-it}

Un cambio se queda en tu computadora hasta que se hace commit y se sube. Si tu repositorio está conectado a un [repo de planes](../concepts/plan-repo.md) del equipo, los planes nuevos viven ahí y agi los comparte por sí solo. Consulta [Da seguimiento al trabajo en equipo](../workflows/team-tracking.md).

## Comandos {#commands}

Ejecútalos en una terminal. Necesitan `planning` u otro elemento que trabaje con planes.

| Comando | Qué hace |
|---|---|
| `agi run plan` | Abre la lista de planes, con su avance |
| `agi run plan progress --plan 12-2026/bookings-export` | Muestra el estado de cada ticket |
| `agi run find BOE-7K2MX` | Muestra qué es un id y qué plan lo tiene |
| `agi run query --plan 12-2026/bookings-export "SELECT question, answer, why FROM decisions"` | Muestra las decisiones |
| `agi run plan publish --plan 12-2026/bookings-export` | Hace commit solo de este plan y sube tu rama |

`publish` se niega cuando otros archivos tienen cambios sin commit, o cuando el plan tiene algo que parece una contraseña o una llave. En un repo de planes no lo necesitas.

## Cuando agi avisa sobre un plan {#when-agi-warns-about-a-plan}

Dos ramas pueden cambiar un mismo plan, y git las une. Pueden quedar dos cosas pendientes, y una línea con `warning:` las nombra:

- Un registro apunta a otro que otra rama borró. agi omite solo ese vínculo, y el resto del plan funciona.
- Las dos ramas cambiaron las mismas líneas de una descripción. Abre el archivo Markdown, deja el texto correcto, borra las líneas de marca, ejecuta `git add` sobre él y termina la fusión.

Si quitas el elemento `planning`, tus planes se quedan donde están.
