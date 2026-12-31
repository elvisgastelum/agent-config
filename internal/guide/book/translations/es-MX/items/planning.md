---
title: Planeación
summary: Te entrevista sobre el trabajo y escribe tickets revisados antes de cualquier código
source: ba74188d428d
---

## Qué cambia para ti {#what-changes-for-you}

Tienes `/planning` (en Codex, `$planning`). Solo tú lo inicias, nunca el agente.

No construye. Lee tu código y pregunta únicamente lo que solo tú puedes decidir: máximo cuatro preguntas a la vez, cada una con una respuesta recomendada y su porqué. Si te saltas una, toma esa respuesta y lo anota.

Pregunta por los huecos y los riesgos, y después divide el trabajo en [tickets](../start/glossary.md#ticket), cada uno con un tamaño y una lista de lo que debe cumplirse cuando esté terminado. Ves el plan completo antes de que acabe la ejecución.

El [plan](../start/glossary.md#plan) se guarda en `.plans`, o en el [repo de planes](../concepts/plan-repo.md) de tu equipo, para sesiones futuras. Cuando el trabajo toca varios repositorios, cada ticket dice a cuál pertenece.

## Un ejemplo {#an-example}

En tu app de reservaciones escribes:

```text
/planning Deja que los miembros exporten sus reservaciones
```

Pregunta, entre otras cosas: "¿La exportación incluye las reservaciones canceladas? Recomiendo que no: los miembros pidieron los viajes que hicieron." Respondes que no.

Escribe dos tickets, el botón y el archivo. La lista del ticket del archivo dice: sin reservaciones canceladas. Después, `agi run plan progress` muestra los dos:

```output
plan 12-2026/bookings-export: progress from local
ticket          tracker  title                     status  owner  source
--------------  -------  ------------------------  ------  -----  ------
1mb4kn7gbeycb6  -        Botón de exportar         todo    -      local
1mb4kn7h389jra  -        Archivo de reservaciones  todo    -      local
```

Con `brief` y `continue` instalados, el informe termina con un aviso: la planeación acabó y el trabajo empieza en una sesión nueva.

```output
Planning done. Start the work in a fresh session: /brief <EPIC-ID> or /continue.
```

Para estos dos tickets, escribe `/continue`. `/brief` es para toda una [épica](../start/glossary.md#epic).

## Opciones de configuración {#settings}

No hay nada que configurar. Una solicitud puede empezar con su tipo: `fix`, `ticket`, `feat`, `epic` o `project`, como en `/planning fix A la exportación le falta el último día`.

El elemento [Seguimiento](../items/track.md) define dónde se les da seguimiento a los tickets, por ejemplo en un tablero de Kaneo.

## Funciona bien con {#works-well-with}

[Continue](../items/continue.md) construye uno o varios tickets, y [Brief](../items/brief.md) prepara toda una épica. [Escalera de modelos](../items/model-ladder.md) trae agentes para las lecturas. Con [PRD](../items/prd.md), `/planning PRD-BOOKINGS-001` planea a partir de una especificación terminada. Consulta [De la idea a los tickets](../workflows/idea-to-tickets.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**No quiere cambiar código.** En Claude Code, una protección mantiene la sesión en el plan, incluso después de `/compact`. Inicia una sesión nueva, por ejemplo con `/clear`, y escribe `/continue`. En los demás agentes la regla es solo texto.

**Pregunta demasiado.** Di "Toma tus recomendaciones para lo que falta."

Para un cambio de una línea, sáltate la planeación y pídeselo directo a tu agente.

**Tu equipo no ve el plan nuevo.** En Claude Code, una sesión de planeación no comparte nada con el repo de planes. Lo hace el siguiente comando de agi que ejecutes después, por ejemplo `agi run plan progress` en tu terminal. Sin un repo de planes, tú haces commit de `.plans` y lo subes.

**Después se pierde una decisión.** `/continue` lee el ticket, no todas las decisiones del plan. Antes de que termine la sesión, revisa que las tuyas estén en la lista de algún ticket.
