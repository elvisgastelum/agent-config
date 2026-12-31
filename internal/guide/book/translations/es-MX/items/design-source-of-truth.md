---
title: Figma como fuente de verdad
summary: Haz de Figma la fuente de verdad para planear y construir el trabajo
source: 4cd9584fd690
---

## Qué cambia para ti {#what-changes-for-you}

No escribes nada nuevo. `/planning`, `/brief` y `/continue` piden el enlace de Figma de cada pantalla y deciden a partir de él.

Te preguntan sobre lo que el diseño no muestra, como una pantalla sin reservaciones o un error.

Cada requisito apunta a su lugar en Figma, o queda anotado que no está en el diseño y quién lo decidió. Después de construir, el resultado se compara con el diseño. En Figma solo se lee.

Tu agente necesita el [servidor MCP](../start/glossary.md#mcp-server) de Figma. Este elemento no lo instala: configúralo e inicia sesión tú.

## Un ejemplo {#an-example}

Escribes:

```text
/planning Deja que los miembros exporten sus reservaciones https://www.figma.com/design/<fileKey>/bookings?node-id=12-3
```

Copia el enlace del frame, que trae `node-id=`. El enlace al archivo completo no basta.

El agente pregunta: "El diseño no tiene pantalla para un miembro sin reservaciones. Recomiendo un botón gris y el texto 'Todavía no tienes reservaciones'." Dices que sí, y eso queda en el [ticket](../start/glossary.md#ticket).

Después de construir, `/continue` encuentra un espacio de 12 entre filas donde Figma tiene 16, y lo corrige. Cuando no puede saber cuál es el correcto, te pregunta.

## Opciones de configuración {#settings}

Cada tipo de trabajo tiene un modo.

| Modo | Qué significa |
|---|---|
| `required` | Se detiene hasta que haya un diseño, o hasta que digas por qué no. |
| `suggested` | Pregunta una vez y sigue. |
| `off` | No pregunta. |

Los valores predeterminados sirven para empezar.

Cuando todas tus pantallas tengan diseño, ejecuta `agi install design-source-of-truth --design-frontend required`. Cuando tu trabajo de backend no tenga nada que ver con pantallas, usa `--design-backend off`. Para un solo plan, escribe `design=required` en tu solicitud de `/planning`.

Para el trabajo que empieza en Figma, el agente te muestra cada pantalla junto a su diseño cuando termina una épica, y espera a que digas que sí. `--design-human-review` define qué trabajo lo necesita.

## Funciona bien con {#works-well-with}

Las preguntas y las comprobaciones son pasos de [Planeación](../items/planning.md), [Brief](../items/brief.md) y [Continue](../items/continue.md), así que instala al menos uno. [Escalera de modelos](../items/model-ladder.md) trae los agentes que leen Figma. Consulta [Empieza por el diseño](../workflows/design-first.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**Nunca pide un enlace.** Este elemento y el que ejecutas, como `planning`, necesitan el mismo [alcance](../concepts/scopes.md): los dos para tu usuario, o los dos en el mismo repositorio. `agi catalog` te lo muestra.

**Dice que no puede leer el diseño.** Inicia sesión en el servidor MCP de Figma y revisa que puedas abrir el archivo.

**Se detiene porque un diseño cambió.** Pregunta si toma el cambio o se queda con la versión con la que se planeó el ticket.
