---
title: Protecciones
summary: Las comprobaciones que rechazan el uso de una herramienta, y qué hacer entonces
source: 5a0bd68808e9
---

Una [protección](../start/glossary.md#guard) es una pequeña comprobación que se ejecuta antes de un paso de tu agente: escribir un archivo, ejecutar un comando o iniciar un agente auxiliar. Rechaza el paso cuando rompe una regla. Una regla escrita como texto se puede pasar por alto en una sesión larga. Una comprobación no se olvida.

![Una protección revisa un paso antes de que se ejecute: los pasos permitidos se ejecutan y los rechazados no](guards.svg)

Las protecciones solo funcionan en Claude Code. Codex, OpenCode y Pi reciben las mismas reglas como texto, así que revisa tú su trabajo más seguido.

Una protección es una ayuda, no un candado: atrapa errores. No reemplaza las preguntas de permisos de Claude Code ni tu propia revisión.

## Qué protecciones hay {#which-guards-there-are}

Las protecciones vienen con los [elementos](../start/glossary.md#item):

| Elemento | Cuándo | Rechaza |
|---|---|---|
| `planning` | en una [sesión](../start/glossary.md#session) donde escribiste `/planning` | cambios a archivos fuera de `.plans`, y comandos que no están en su lista |
| `prd` | durante `/prd` | cambios a cualquier cosa que no sean los PRD del [repo de planes](../concepts/plan-repo.md) |
| `sprint` | durante `/sprint` | cambios a cualquier cosa que no sean las páginas de sprints, el roadmap y los PRD |
| `commit` | siempre | commits con más de una línea de título, o con líneas que nombran al agente |
| `brief` | siempre | un brief incompleto, o un agente auxiliar para un plan o una revisión en el peldaño equivocado de la [escalera](../start/glossary.md#ladder) |
| `model-ladder` | siempre | leer completo un archivo de texto largo (350 líneas o más) en la sesión principal |

## Cómo se ve un rechazo {#what-a-refusal-looks-like}

Con saltos de línea agregados:

```output
This session is in planning mode: file writes are allowed
only under .plans/ at the repository root. Planning only
writes the plan in .plans/. To do this work, start a fresh
session (/clear or a new session) and run /brief or
/continue there.
```

El mensaje dice que la sesión está en la planeación y solo puede escribir en la carpeta de planes, y que hagas el trabajo en una sesión nueva.

## Qué haces tú {#what-you-do}

Casi siempre, nada. El agente lee el rechazo, que dice qué hacer en su lugar, y sigue. Después de un commit rechazado, por ejemplo, vuelve a escribir el mensaje como una sola línea de título. Un rechazo no es un error de tu proyecto, y el paso rechazado no escribió nada.

Si tú pediste ese paso, primero termina el plan. Después inicia una sesión nueva para el otro trabajo. Las protecciones de `planning`, `prd` y `sprint` siguen activas, también después de `/compact`. También rechazan las [herramientas de agi](../items/mcp-server.md) que escriben para tu equipo, como apartar un ticket.

Si el agente se detiene y dice que ninguna forma permitida sirve, lee el mensaje y decide. Si lo intenta una y otra vez de otras formas, detenlo.

Cuando los pasos se rechazan con `agi: not found`, la protección no pudo arrancar. Consulta [Solución de problemas](../concepts/troubleshooting.md).
