---
title: Línea de estado
summary: Muestra la carpeta, la rama de git, el modelo, el contexto y el consumo de tus límites en Claude Code
source: 48e5e3b7d7c3
---

## Qué cambia para ti {#what-changes-for-you}

Tienes una línea en la parte de abajo de Claude Code. No escribes nada para verla. En tu app de reservaciones se ve así:

```output
⚡➜ bookings (* export-bookings) | Sonnet | ctx 42% | 5h:19% 7d:31%
```

| Parte | Qué te dice |
|---|---|
| `bookings` | La carpeta en la que trabajas |
| `export-bookings` | La rama de git |
| `*` | Hay algo sin commit, quizá un archivo nuevo |
| `Sonnet` | El modelo |
| `ctx 42%` | Qué tan llena está la memoria de esta [sesión](../start/glossary.md#session) |
| `5h:19%` | Cuánto llevas usado de tu límite de cinco horas |
| `7d:31%` | Cuánto llevas usado de tu límite semanal |

La línea la hace tu computadora, no el modelo, así que no gasta nada de tus límites.

## Un ejemplo {#an-example}

Construyes la exportación, y la línea dice `ctx 85%`. Pronto Claude Code acortaría la conversación y se perderían detalles. Terminas el [ticket](../start/glossary.md#ticket) y empiezas el siguiente en una sesión nueva.

Haces commit, pero el `*` sigue ahí. Un archivo de pruebas nuevo todavía no está en el commit.

Luego ves `5h:90%`. Dejas para más tarde la ejecución grande con varios agentes.

## Opciones de configuración {#settings}

No hay nada que configurar, y no puedes elegir las partes. La línea ocupa el lugar de tu propia línea de estado, si tienes una. Al desinstalar, regresa la tuya.

## Funciona bien con {#works-well-with}

[Escalera de modelos](../items/model-ladder.md) manda las lecturas largas a los auxiliares, así que `ctx` crece más despacio. [Planeación](../items/planning.md) y [Continue](../items/continue.md) mantienen el trabajo en tickets, así que pierdes poco al iniciar una sesión nueva.

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**La línea está vacía.** Claude Code pregunta si confías en la carpeta. No muestra la línea antes de que aceptes.

**Falta `ctx`, `5h` o `7d`.** Una parte sin valor se omite. Los valores llegan con la primera respuesta. Los dos límites solo aparecen con una suscripción de Claude, como Pro o Max.

**Hay un código corto en lugar de la rama.** No estás en una rama, así que ves el commit.

**La línea desapareció.** La opción `disableAllHooks` de Claude Code también la apaga.
