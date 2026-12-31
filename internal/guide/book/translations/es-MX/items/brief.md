---
title: Brief
summary: Escribe un brief revisado para construir una épica en una sesión nueva
source: 8c70f7d43b96
---

## Qué cambia para ti {#what-changes-for-you}

Tienes `/brief <ID>` (en Codex, `$brief`). Prepara toda una [épica](../start/glossary.md#epic), un grupo de tickets con un solo resultado, para construirla. El ID es el de una épica o un ticket, de un plan o de un tablero de Kaneo (ahí también sirve un enlace).

Primero te muestra los tickets que faltan, los criterios vagos y los tickets que se bloquean entre sí. Después hace cuatro preguntas, escribe el [brief](../start/glossary.md#brief) y lo copia a tu portapapeles. No construye nada.

Luego, una sesión nueva construye todos los tickets. Cuando un plan abarca varios repositorios, el brief solo trae los tickets del repositorio en el que estás.

## Un ejemplo {#an-example}

La exportación de reservaciones ya es una épica con cinco tickets. Escribes `/brief <ID>`. Para encontrar los ID de las épicas de un plan:

```sh
agi run query --plan 12-2026/bookings-export "SELECT id, title FROM epics"
```

Te hace estas preguntas. Si no estás seguro, elige la opción que recomienda.

| Pregunta | Opciones |
|---|---|
| Tickets que faltan | Crearlos ahora, anotarlos en el brief o dejarlos fuera |
| Cuántos tickets a la vez | En olas, o uno por uno |
| A dónde van los tickets terminados | A la rama propia de la épica, o a otra |
| Qué tan estrictas son las revisiones | Más fuertes cuando hay más riesgo, siempre las más fuertes, o una rápida para cambios sin riesgo |

El brief empieza con su comando, como `/continue parallel 2`. Pégalo completo en una sesión nueva en el mismo repositorio.

Con una rama de la épica, el agente fusiona cada ticket en ella cuando pasan las comprobaciones. Después abre un solo pull request para la épica y lo fusiona solo cuando le dices que sí en el chat. Con otra rama, como `main`, los tickets se fusionan directo en ella.

## Opciones de configuración {#settings}

No hay nada que configurar. Respondes las cuatro preguntas cada vez.

## Funciona bien con {#works-well-with}

La sesión nueva construye con [Continue](../items/continue.md), así que también necesitas ese elemento. [Planeación](../items/planning.md) escribe la épica, [Escalera de modelos](../items/model-ladder.md) trae agentes auxiliares y [Commit](../items/commit.md) escribe los títulos de los commits. Para un solo ticket o una sola [ola](../start/glossary.md#wave), usa `/continue`. Consulta [Construye en olas paralelas](../workflows/parallel-waves.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**No hay nada en tu portapapeles.** El informe nombra un archivo en `~/.local/state/agent-config/briefs`. Copia su texto.

**"brief-guard" rechaza algo** en Claude Code. Al brief le falta una sección, o un agente auxiliar iba a usar el [peldaño](../start/glossary.md#rung) que no era. El agente lo corrige por sí solo.

**La ejecución se detiene y te pregunta.** Lo hace cuando hay un ticket bloqueado, quedan fallas después de tres revisiones, las comprobaciones siguen fallando o no está seguro de cómo resolver un conflicto al fusionar.
