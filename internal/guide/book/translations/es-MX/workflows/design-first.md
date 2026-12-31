---
title: Empieza por el diseño
summary: Construye lo que muestra el diseño y pregunta por lo que deja fuera
source: 4a5064f9ba53
---

Un agente que construye una pantalla a partir de una descripción inventa lo que no dijiste: textos, pantallas vacías, mensajes de error. En este flujo de trabajo primero lee el diseño, y pregunta por lo que el diseño deja fuera.

## Cuándo usarlo {#when-to-use-it}

Úsalo cuando una pantalla tiene un diseño en Figma o FigCraft. Sáltatelo para trabajo sin pantalla, o cuando no hay un diseño que seguir.

## Quién hace qué {#who-does-what}

![El frame del diseño muestra un estado y tú decides los que faltan, así que cada estado del ticket tiene un origen; después el resultado se compara con el diseño](design-first.svg)

El elemento `design-source-of-truth` no tiene un comando propio. Agrega sus reglas a `/planning`, `/brief` y `/continue` cuando están instalados en el mismo [alcance](../concepts/scopes.md).

También necesitas el [servidor MCP](../start/glossary.md#mcp-server) de tu herramienta de diseño. Tú lo agregas a tu agente, y en Figma además inicias sesión en él: agi no lo instala. Cuando el agente no puede leer el diseño, debe decirlo y no adivinar.

1. **Tú** escribes `/planning` (`$planning` en Codex) con la solicitud y un enlace al frame exacto, uno por cada pantalla. Ese enlace trae `node-id=`. Si el enlace es de un archivo completo, el agente te pide el frame.
2. **El agente** lee solo esos frames. Nunca cambia un diseño.
3. **El agente** pregunta por cada cosa que el diseño deja fuera, como qué muestra la pantalla cuando no hay nada, mientras carga, cuando algo falla y cuando todo sale bien. Cada pregunta tiene una respuesta recomendada.
4. **Tú** respondes, o dices que no aplica.
5. **El agente** anota para cada requisito de qué parte del diseño viene, o que "no está en el diseño" y quién lo decidió.
6. **Tú** escribes `/continue` para construir. **El agente** vuelve a leer los frames antes de un ticket. Si uno cambió, se detiene y pregunta qué versión vale.
7. **El agente** compara el resultado con el diseño. Cada diferencia se corrige, se pregunta o se deja para un ticket posterior.
8. **Tú** ves cada diseño al final de toda la [épica](../start/glossary.md#epic), junto a la pantalla construida cuando la app se puede ejecutar. De forma predeterminada, solo el trabajo que empieza en el diseño tiene este paso; `--design-human-review` lo cambia. Lo apruebas o dices qué está mal.

Cuando el diseño y el código no coinciden, de forma predeterminada gana el diseño, pero el agente te pregunta.

### Qué tan estricto es {#how-strict-it-is}

Depende del tipo de trabajo. `required` se detiene hasta que el punto se resuelve o decides seguir sin eso. `suggested` pregunta una vez, lo anota y sigue. `off` no hace nada.

De forma predeterminada es `required` para el trabajo que empieza en el diseño, `suggested` para otras pantallas y para el backend que hay detrás, y `off` para lo demás. Una opción de la instalación lo cambia:

```sh
agi install design-source-of-truth --design-frontend required
```

## Un ejemplo {#an-example}

```text
/planning Agrega el diálogo de exportación https://www.figma.com/design/<fileKey>/bookings?node-id=12-3
```

El frame muestra el diálogo solo cuando todo sale bien, con una lista de reservaciones y un botón. El agente pregunta por lo demás, y tú decides:

| Estado | ¿Está en el diseño? | Decisión |
|---|---|---|
| Éxito | sí | como está dibujado |
| Vacío (sin reservaciones) | no | "Todavía no tienes reservaciones", sin botón |
| Cargando | no | el botón muestra "Preparando..." |
| Error | no | "La exportación falló. Inténtalo de nuevo." |

## Errores comunes {#usual-mistakes}

- **Mandas el enlace al archivo completo.** Manda el enlace al frame exacto de cada pantalla.
- **Una pantalla existe en dos versiones.** Di cuál es la actual.
- **A una pregunta sobre un estado que falta respondes "solo haz que se vea bien".** Da el texto, o acepta la respuesta recomendada.
- **Esperas que el agente corrija el diseño.** El agente te dice qué hay que arreglar en el diseño. El cambio lo haces tú, o la persona que diseña.

## Instálalo {#install-it}

```sh
agi install planning
agi install continue
agi install design-source-of-truth
```

Consulta [Figma como fuente de verdad](../items/design-source-of-truth.md), [Planeación](../items/planning.md) y [Continue](../items/continue.md). Reinicia las sesiones que ya estaban abiertas.
