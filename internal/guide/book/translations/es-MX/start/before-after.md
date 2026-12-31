---
title: Antes y después
summary: La misma tarea sin agi y después con agi
source: a333abfebfe4
---

La tarea: los miembros de una pequeña app de reservaciones pueden exportar sus reservaciones como archivo, sin las canceladas. Lleva dos días. Es un ejemplo, no una medición.

## Sin agi {#without-agi}

1. Lunes: describes la exportación. El agente lee muchos archivos y luego pregunta o adivina.
2. Dices en el chat que las reservaciones canceladas no van. El agente construye el botón de exportar.
3. Martes: una [sesión](../start/glossary.md#session) nueva construye el archivo. Ve el código, pero no el chat, y esta vez las reservaciones canceladas terminan en el archivo.
4. Te das cuenta en la revisión y lo vuelves a explicar.
5. Alguien de tu equipo pregunta cómo va. La respuesta está en tu cabeza.

También puede salir bien. Una nota en tu archivo de instrucciones, o seguir en la misma sesión, evita parte de esto.

![Sin agi, la segunda sesión no sabe la decisión; con agi, la lee en el ticket guardado](before-after.svg)

## Con agi {#with-agi}

Instalaste los elementos `planning`, `continue`, `model-ladder` y `commit`. En Codex escribes `$planning` y `$continue`.

**Lunes.** Escribes `/planning Deja que los miembros exporten sus reservaciones`. El agente lee el código y pregunta: ¿la exportación incluye las reservaciones canceladas? Recomienda una respuesta y explica por qué. Tú respondes que no. Guarda la pregunta, la respuesta y la razón en un [plan](../start/glossary.md#plan). Después divide el trabajo en dos [tickets](../start/glossary.md#ticket): el botón y el archivo. Cada uno tiene una lista de lo que debe cumplirse cuando esté terminado. La lista del segundo dice: sin reservaciones canceladas. Todavía no se cambia código.

Luego abres una sesión nueva, escribes `/continue` y eliges el primer ticket. El agente crea una rama, escribe el cambio con pruebas, lo revisa, ejecuta las comprobaciones de tu proyecto, hace commit y abre un pull request. Tú lo lees y lo fusionas. Con `model-ladder`, unos agentes auxiliares hacen las lecturas y las ediciones simples. Con `commit`, cada commit es una sola línea de título.

**Martes.** Escribes `/continue` otra vez. La sesión nueva lee el segundo ticket, y tu decisión está en su lista. La razón se queda en el plan, donde la puedes consultar. El nombre del plan empieza con su mes:

```sh
agi run query --plan 12-2026/bookings-export "SELECT answer, why FROM decisions"
```

```output
answer  why
------  ---------------------------------------------
No      Los miembros pidieron los viajes que hicieron
```

Cuando hayas subido el plan, alguien de tu equipo que también tenga agi con el elemento `planning` ve el estado de los tickets con `agi run plan progress`.

## Qué cambió {#what-changed}

| Paso | Sin agi | Con agi |
|---|---|---|
| Antes del primer código | Describes la tarea | También respondes preguntas y obtienes tickets |
| Dónde quedan las decisiones | En el chat | En `.plans` |
| Segunda sesión | Empieza sin el chat | Empieza con el ticket |
| Commits | Como los escribe el agente | Una línea de título |
| Tu propio trabajo | Volver a explicar lo que se perdió | Responder preguntas, leer el plan |

## Los pasos de más {#the-extra-steps}

La segunda forma no es gratis. Primero instalas elementos. Respondes preguntas y lees un plan antes de que haya código. Las revisiones y los agentes auxiliares son más ejecuciones de agentes en cada ticket. El plan son archivos en tu repositorio, de los que haces commit.

Vale la pena cuando el trabajo ocupa varias sesiones o a varias personas. Para un cambio de una línea es demasiado: pídeselo directo a tu agente.

Sigue con [Inicio rápido](../start/quick-start.md), o con [De cero a experto](../start/zero-to-hero.md) para ver todo el camino con más detalle.
