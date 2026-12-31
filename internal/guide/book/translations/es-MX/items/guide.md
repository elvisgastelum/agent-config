---
title: Guía de agi
summary: Una skill que enseña a los agentes los comandos, los elementos y los flujos de trabajo
source: 30e17454ee14
---

## Qué cambia para ti {#what-changes-for-you}

Preguntas con tus propias palabras, y tu [agente](../start/glossary.md#runtime) encuentra el comando de agi que corresponde. No necesitas saberte los comandos.

El elemento agrega dos cosas. La [skill](../start/glossary.md#skill) `agi` le da al agente un panorama de los flujos de trabajo, los comandos y los [elementos](../start/glossary.md#item). Dos frases en su archivo de instrucciones (`CLAUDE.md` o `AGENTS.md`) le dicen que busque un comando antes de usar uno que no conoce.

El texto también dice qué puede hacer el agente:

- Los comandos que solo leen, los puede ejecutar libremente.
- Los comandos que cambian algo, los ejecuta solo cuando tú se lo pediste, o cuando una acción que iniciaste lo indica.
- `agi uninstall` y `agi self-update` nunca los ejecuta por su cuenta.

El agente no lee las páginas que estás leyendo. Su texto es más corto: `agi guide` lo muestra.

Tus páginas también vienen con agi, aun sin este elemento. `agi guide --serve` las abre en tu navegador, y `agi guide --epub` las escribe como un archivo para un lector de libros electrónicos. Con `--lang=es-MX`, las dos salen en español.

## Un ejemplo {#an-example}

Planeaste la exportación de tu app de reservaciones con [Planeación](../items/planning.md). Días después preguntas:

```text
¿Qué falta de la exportación?
```

El agente busca cómo muestra agi eso, ejecuta `agi run plan progress` y te dice qué [tickets](../start/glossary.md#ticket) siguen abiertos.

## Opciones de configuración {#settings}

No hay nada que configurar, pero tú decides si lo conservas. agi agrega la guía por sí solo cuando instalas el primer elemento para tu usuario, y te avisa. El aviso dice que la guía viene con todo lo que instalas para tu usuario, y cómo quitarla. Con saltos de línea agregados:

```output
note guide was added too: agent-config installs it
with everything at user scope. To remove it,
run `agi uninstall guide`.
```

Un `agi install` sin más también la agrega, y lo mismo hace una actualización de agi cuando tienes elementos instalados para tu usuario. Un elemento que instalas para un repositorio no la trae.

`agi uninstall guide` la quita, y agi recuerda de qué agentes. Ninguna instalación o actualización posterior la vuelve a agregar a esos, pero un agente que configures después sí la recibe. `agi install guide` la trae de regreso.

Para quitarla de un solo agente, agrega `--runtime codex`, por ejemplo. Para ponerla de nuevo ahí, nombra todos los agentes que la deben tener, como `agi install guide --runtime claude --runtime codex`.

## Funciona bien con {#works-well-with}

Todos los elementos. Elementos como [Planeación](../items/planning.md) traen instrucciones para su propio trabajo, y la guía ayuda con lo demás. Para encontrar tú una forma de trabajar, consulta [Elige un flujo de trabajo](../start/choose.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**El agente no conoce agi.** La sesión estaba abierta antes de la instalación. Inicia una nueva.

**El agente adivina un comando.** Di "Búscalo con `agi guide`".

**Quitaste tu último elemento, pero la guía sigue ahí.** Se queda hasta que ejecutes `agi uninstall guide`.
