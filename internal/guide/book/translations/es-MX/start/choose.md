---
title: Elige un flujo de trabajo
summary: Encuentra el flujo de trabajo para la tarea que tienes enfrente
source: 4d49273f2192
---

Responde la primera pregunta y sigue el enlace. Con dos preguntas como máximo tienes un flujo de trabajo,
que es una forma de trabajar con tu agente, y el elemento que hay que instalar para él.

## Pregunta 1: ¿Qué tienes enfrente? {#question-1-what-do-you-have-in-front-of-you}

- [Un cambio pequeño que ya está claro](#no-workflow)
- [Algo nuevo por construir](#question-2-where-does-the-work-come-from)
- [Un trabajo que ya está en marcha, pero no va bien](#question-3-what-gets-in-the-way)

## Pregunta 2: ¿De dónde viene el trabajo? {#question-2-where-does-the-work-come-from}

- [De una idea mía, o de un cambio más grande](#from-an-idea-to-tickets)
- [De un diseño en Figma](#start-from-the-design)
- [De solicitudes de clientes o socios, más de las que caben a la vez](#from-requests-to-sprints)

## Pregunta 3: ¿Qué te estorba? {#question-3-what-gets-in-the-way}

- [Los tickets se esperan entre sí aunque podrían avanzar al mismo tiempo](#build-in-parallel-waves)
- [Un agente regresa con algo distinto de lo que pedí](#delegate-work-to-agents)
- [Las sesiones largas se vuelven lentas o caras, u olvidan lo que decidimos](#save-context)
- [Somos varias personas y nadie ve quién hace qué](#track-work-as-a-team)

## Sin flujo de trabajo {#no-workflow}

No lo necesitas. Abre tu agente y dile el cambio en un solo mensaje: un error de dedo, una etiqueta nueva, una
prueba más. No hay plan ni nada que instalar.

Un cambio es pequeño cuando puedes decir en una frase cuándo está terminado y lo puedes revisar por tu cuenta
en unos minutos. Una pregunta sobre el código tampoco necesita un flujo de trabajo.

Si mientras trabajas encuentras decisiones que tomar, detente y regresa a la
[pregunta 2](#question-2-where-does-the-work-come-from).

## De la idea a los tickets {#from-an-idea-to-tickets}

El agente te entrevista y tú decides. Obtienes tickets, cada uno con su comprobación. No se cambia código
mientras planeas. Después, en una sesión nueva, `/continue` los construye (en Codex, `$continue`).

Instala:

- `agi install planning`
- `agi install continue`, para construir los tickets

Cómo funciona: [De la idea a los tickets](../workflows/idea-to-tickets.md)

## Empieza por el diseño {#start-from-the-design}

Le das al agente el enlace de un frame de Figma. Te pregunta por los estados que el diseño no muestra,
como vacío, cargando y error. Al final compara el resultado con el diseño. Solo lee
Figma y nunca lo cambia.

Instala:

- `agi install planning`
- `agi install continue`, para construir los tickets
- `agi install design-source-of-truth`, que les agrega a los dos las reglas de diseño

Cómo funciona: [Empieza por el diseño](../workflows/design-first.md)

## De las solicitudes a los sprints {#from-requests-to-sprints}

Una solicitud se convierte en un PRD (documento de requisitos de producto): una página con el problema y las reglas. El
PRD se convierte en tickets, y los tickets entran en un sprint: un periodo fijo, como dos semanas, con el
trabajo que cabe.

Necesitas un [repo de planes](../concepts/plan-repo.md). Es un repositorio de git de tu equipo donde agi guarda
los PRD.

Instala:

- `agi install prd`
- `agi install planning`, para los tickets
- `agi install sprint`, para los sprints

Cómo funciona: [De las solicitudes a los sprints](../workflows/requests-to-sprints.md)

## Construye en olas paralelas {#build-in-parallel-waves}

Una ola es un grupo de tickets que se pueden construir al mismo tiempo. La planeación guarda los tickets y
su orden. Después, `/continue parallel-wave` construye la siguiente ola, con sus tickets en paralelo (en
Codex, `$continue parallel-wave`). Cada ticket tiene su propia carpeta y su propio pull request.

Instala:

- `agi install planning`
- `agi install continue`

Cómo funciona: [Construye en olas paralelas](../workflows/parallel-waves.md)

## Delega trabajo a los agentes {#delegate-work-to-agents}

Aprendes a escribir un brief: el objetivo, los archivos, una comprobación y qué informar. Los agentes empiezan con un
modelo barato y suben a uno más potente solo cuando hace falta.

Instala: `agi install model-ladder`

Cómo funciona: [Delega trabajo a los agentes](../workflows/delegation.md)

## Ahorra contexto {#save-context}

Una sesión recuerda todo lo que lee y se vuelve más lenta. Unos agentes más baratos leen los archivos largos y
los registros, y regresan solo la respuesta.

Instala: `agi install model-ladder`

Cómo funciona: [Ahorra contexto](../workflows/saving-context.md)

## Da seguimiento al trabajo en equipo {#track-work-as-a-team}

Tus planes conservan los tickets, y tú eliges dónde ve el equipo el avance. Si no eliges, el
modo es `solo`, para una sola persona. Por eso un equipo indica un modo, desde la carpeta del repositorio.

Instala:

- `agi install planning`
- `agi install continue`, para construir los tickets
- `agi install track --tracking shared --project .`

La opción `--project .` guarda la elección en un archivo del repositorio. Tu equipo también la tiene cuando
se hace commit de ese archivo. `shared` es uno de los tres modos para un equipo:

- `shared` hace commit de los planes en este repositorio.
- `plan-repo` los guarda en un repositorio del equipo. Elígelo cuando tengas varios repositorios
  de código. Necesita [unos pasos más](../concepts/plan-repo.md#set-it-up).
- `kaneo` guarda los tickets en Kaneo, una herramienta de seguimiento del trabajo.

Cómo funciona: [Da seguimiento al trabajo en equipo](../workflows/team-tracking.md)

## Te sirve más de uno {#more-than-one-fits}

Empieza por el que va primero. Un diseño y una idea van juntos: con los dos elementos
instalados, la planeación también lee el diseño. Las olas vienen después de los tickets. Ahorrar contexto ayuda en
todos.

Para seguir una idea por la planeación, las olas y la fusión, lee [De cero a
experto](../start/zero-to-hero.md).

## Los siete de un vistazo {#all-seven-at-a-glance}

| Tu situación | Flujo de trabajo | Instala |
|---|---|---|
| Una idea o un cambio más grande | [De la idea a los tickets](../workflows/idea-to-tickets.md) | [`planning`](../items/planning.md) y [`continue`](../items/continue.md) |
| Un diseño en Figma | [Empieza por el diseño](../workflows/design-first.md) | [`planning`](../items/planning.md), [`continue`](../items/continue.md) y [`design-source-of-truth`](../items/design-source-of-truth.md) |
| Más solicitudes de las que caben a la vez | [De las solicitudes a los sprints](../workflows/requests-to-sprints.md) | [`prd`](../items/prd.md), [`planning`](../items/planning.md) y [`sprint`](../items/sprint.md) |
| Los tickets se esperan entre sí | [Construye en olas paralelas](../workflows/parallel-waves.md) | [`planning`](../items/planning.md) y [`continue`](../items/continue.md) |
| El agente regresa con otra cosa | [Delega trabajo a los agentes](../workflows/delegation.md) | [`model-ladder`](../items/model-ladder.md) |
| Las sesiones largas se vuelven lentas u olvidan | [Ahorra contexto](../workflows/saving-context.md) | [`model-ladder`](../items/model-ladder.md) |
| Nadie ve quién hace qué | [Da seguimiento al trabajo en equipo](../workflows/team-tracking.md) | [`planning`](../items/planning.md), [`continue`](../items/continue.md) y [`track`](../items/track.md) |
