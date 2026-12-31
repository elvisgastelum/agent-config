---
title: Escalera de modelos
summary: Los agentes baratos hacen las lecturas y las ediciones simples, así la sesión principal se mantiene pequeña
source: 7a9579014f96
---

## Qué cambia para ti {#what-changes-for-you}

No escribes nada nuevo. Tu [sesión](../start/glossary.md#session) principal reparte trabajo a [agentes](../start/glossary.md#agent) auxiliares con modelos más baratos: lecturas largas, registros, búsquedas en la web, ediciones simples y revisiones.

Cada auxiliar regresa una respuesta corta, así que el contenido de los archivos no llena la memoria de la sesión. La sesión se queda con lo que requiere pensar: las decisiones, las causas de los errores y el código de seguridad o de datos.

Los auxiliares tienen tres [peldaños](../start/glossary.md#rung), o niveles: fast, balanced y deep (rápido, equilibrado y profundo). En Claude Code son Haiku, Sonnet y Opus.

Las lecturas y las ediciones simples empiezan en el peldaño barato y suben al siguiente cuando una respuesta se queda corta. Las revisiones empiezan más arriba, sobre todo si el cambio tiene riesgo.

## Un ejemplo {#an-example}

En tu app de reservaciones preguntas: "¿Dónde decidimos qué reservaciones entran en la exportación?" La sesión inicia el agente `ladder-read-fast`, que responde con nombres de archivos y números de línea, y la sesión abre solo esas líneas.

En Claude Code, una [protección](../start/glossary.md#guard) no deja que la sesión principal lea completo un archivo de texto largo. El mensaje dice que leerlo completo llena el contexto principal, y que le pase la pregunta a un agente. Salida abreviada:

```output
agent-config: src/bookings.ts has 350+ lines; reading it whole fills the main context.
To understand it, delegate the question to the ladder-read-fast agent
```

No es un error. La sesión sigue por sí sola, con un auxiliar o con una parte del archivo.

## Opciones de configuración {#settings}

Los valores predeterminados sirven para empezar.

Usa `--model` cuando tu cuenta no tenga algún modelo, o en Codex. Ahí todos los peldaños usan el modelo de tu sesión y solo cambia el esfuerzo (cuánto razona). Puedes dar modelos más baratos con `agi install model-ladder --model codex:fast=<model id>`.

Usa `--min-lines` cuando la protección rechace demasiado seguido con tu código: `agi install model-ladder --min-lines 600`.

`--component` agrega partes, pero no quita ninguna. Para quitar la protección:

```sh
agi uninstall model-ladder
agi install model-ladder --component=agents --component=skill --component=instructions --component=review-models
```

## Funciona bien con {#works-well-with}

[Planeación](../items/planning.md), [Brief](../items/brief.md) y [Continue](../items/continue.md) usan estos agentes. Sin la escalera, la sesión hace ese trabajo ella misma. Consulta [Ahorra contexto](../workflows/saving-context.md) y [Delega trabajo a los agentes](../workflows/delegation.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

La sesión lee un archivo ella misma. Eso está bien con archivos cortos y con las líneas que va a cambiar.

Fuera de Claude Code no hay protección, solo la regla como texto. Recuérdaselo al agente: "Usa la escalera de modelos para esto."

Para comprobar que los agentes corren, prueba uno en tu shell. Es una ejecución de verdad y cuenta para tu consumo:

```sh
agi run delegate read "¿Qué archivo muestra las reservaciones?"
```

Muestra solo la respuesta, o un error que dice por qué no corrió.
