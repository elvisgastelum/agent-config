---
title: Glosario
summary: Las palabras que usa esta guía, una línea para cada una
source: 8c4b4b0b6b5c
---

## Acción {#action}

Algo que inicias tú al escribir su nombre, como `/planning` (`$planning` en Codex).

## Agente {#agent}

También agente auxiliar: un segundo trabajador que tu sesión inicia para una tarea y que le informa el resultado. El programa con el que hablas tú es el agente de código, o [runtime](#runtime).

## agi {#agi}

El programa del que trata esta guía. Su nombre largo, agent-config, aparece en nombres de carpetas y en algunos mensajes.

## Alcance (scope) {#scope}

Dónde se instala un elemento: para tu usuario, es decir, en todos los repositorios, o solo en un repositorio. Consulta [Alcances](../concepts/scopes.md).

## Apartado (claim) {#claim}

La nota en un repo de planes que dice que un ticket es tuyo, para que nadie más lo empiece. Gana el primer apartado que llega al repo de planes.

## Bandeja de entrada (inbox) {#inbox}

Lo que tu equipo cambió en el repo de planes desde la última vez que tu agente lo revisó, como bloqueos y decisiones nuevas. La muestra `agi run inbox`.

## Bloque de instrucciones (instructions block) {#instructions-block}

Las reglas que un elemento agrega a `CLAUDE.md` o `AGENTS.md`, que el agente lee en cada sesión. Van entre dos líneas que las marcan.

## Brief {#brief}

Un texto que le dice a una sesión nueva qué tickets construir y cómo. Consulta [Brief](../items/brief.md).

## Canal (channel) {#channel}

Qué versiones de agi recibes: estables, de desarrollo o experimentales.

## Catálogo (catalog) {#catalog}

La lista de todos los elementos, que muestra `agi catalog`.

## Elemento (item) {#item}

Una cosa del catálogo que puedes instalar, como [commit](../items/commit.md). Trae juntas sus skills, agentes, reglas y protecciones.

## Épica (epic) {#epic}

Un grupo de tickets que juntos logran un resultado.

## Escalera (ladder) {#ladder}

Tres peldaños, fast, balanced y deep (rápido, equilibrado y profundo), cada uno con un modelo más potente, o con más esfuerzo, que el anterior. El trabajo empieza en el peldaño más barato que lo puede hacer y sube cuando el resultado no alcanza. Consulta [Escalera de modelos](../items/model-ladder.md).

## Gentle AI {#gentle-ai}

Un proyecto aparte con sus propios agentes de revisión. Si los tienes, la [escalera de modelos](../items/model-ladder.md) puede elegir sus modelos.

## Hook {#hook}

Un comando que un agente de código ejecuta por sí solo en cierto momento, como antes de cada uso de una herramienta.

## Kaneo {#kaneo}

Un tablero web de tickets que agi puede usar para dar seguimiento al avance. Es uno de los modos del elemento [track](../items/track.md).

## Ola (wave) {#wave}

Tickets que se pueden construir al mismo tiempo, porque ninguno espera a otro y ninguno cambia los mismos archivos. Consulta [Construye en olas paralelas](../workflows/parallel-waves.md).

## Peldaño (rung) {#rung}

Un nivel de la [escalera](#ladder). Algunas opciones lo llaman tier.

## Plan {#plan}

Lo que pediste, las decisiones y los tickets de un trabajo, guardados como archivos en `.plans`. Consulta [Planes](../concepts/plans.md).

## PRD {#prd}

Un documento de requisitos de producto: una página que dice qué debe hacer un cambio del producto y por qué, antes de que alguien planee cómo. Consulta [PRD](../items/prd.md).

## Producto (product) {#product}

Un id corto para lo que construyes, como `web`. El repo de planes tiene la lista de productos, y cada repositorio de código pertenece a uno.

## Protección (guard) {#guard}

Un hook de agi que rechaza un paso que rompe una regla. Las [protecciones](../concepts/guards.md) solo funcionan en Claude Code.

## Repo de planes (plan repo) {#plan-repo}

Un repositorio de git en el que un equipo guarda los planes, los PRD y las páginas de sprints de todos sus repositorios de código. agi trae y sube los cambios. Consulta [Repo de planes](../concepts/plan-repo.md).

## Runtime {#runtime}

El agente de código que configura agi: Claude Code, Codex, OpenCode o Pi.

## Servidor MCP (MCP server) {#mcp-server}

Un programa que le da más herramientas a un agente de código. [El de agi](../items/mcp-server.md) muestra lo que tu equipo cambió en el repo de planes y le permite al agente apartar un ticket.

## Sesión (session) {#session}

Una conversación con tu agente de código. Una nueva empieza sin la memoria de la anterior.

## Skill {#skill}

Un texto con los pasos para un tipo de trabajo, que el agente carga cuando llega ese trabajo.

## Sprint {#sprint}

Un periodo fijo de días para el que un equipo elige su trabajo.

## Ticket {#ticket}

Una parte del trabajo con un final claro, lo bastante pequeña para un solo pull request.

## Worktree {#worktree}

Una segunda copia de trabajo de un repositorio, con su propia rama, para que los agentes no se estorben.
