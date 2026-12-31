---
title: Por qué agi
summary: El problema que resuelve agi y los casos en los que no lo necesitas
source: d42f87ffeaa5
---

agi prepara el agente de código que ya usas: Claude Code, Codex, OpenCode o Pi. Es un programa de línea de comandos que escribe archivos de texto que tu agente lee, como reglas e instrucciones para un tipo de trabajo. No es un agente de código. En los nombres de carpetas y en algunos mensajes verás su nombre largo, agent-config.

Tú eliges de un catálogo lo que recibe tu agente. Cada cosa del catálogo se llama [elemento](../start/glossary.md#item). Lo agregas con un comando y lo quitas con otro.

![agi instala elementos de un catálogo como archivos que tu agente de código lee al inicio](why.svg)

## En qué te ayuda {#what-it-helps-with}

### Una sesión nueva no sabe lo que decidiste ayer {#a-new-session-does-not-know-what-you-decided-yesterday}

Lo que dijiste en una [sesión](../start/glossary.md#session) ya no está en la siguiente. Con el elemento `planning`, el agente primero te hace preguntas. Guarda tus decisiones en la carpeta `.plans` de tu repositorio y las escribe en las partes del trabajo por hacer, los [tickets](../start/glossary.md#ticket). Con `continue`, una sesión nueva toma un ticket y encuentra ahí lo que decidiste.

### Una sesión larga se llena y pierde lo importante {#a-long-session-fills-up-and-loses-what-matters}

Los archivos y los registros se acumulan en una sola conversación. Con `model-ladder`, unos agentes auxiliares hacen las lecturas y las ediciones simples con un modelo más barato o, en Codex, con menos esfuerzo. Te regresan una respuesta corta, y la sesión principal conserva las decisiones.

### Varios agentes cambian los mismos archivos {#several-agents-change-the-same-files}

El comando `/continue parallel 3` (en Codex, `$continue parallel 3`) construye hasta tres tickets a la vez, cada uno en su propia copia del repositorio y en su propia rama. Los tickets que cambian los mismos archivos se construyen uno después del otro, en [olas](../start/glossary.md#wave) separadas.

### Tu equipo no ve quién hace qué {#your-team-cannot-see-who-does-what}

`track` define dónde se guarda el avance de los planes, por ejemplo en el repositorio de código, en un [repositorio aparte del equipo](../concepts/plan-repo.md) o en un tablero de [Kaneo](../start/glossary.md#kaneo). Después, `agi run plan progress` muestra el estado de cada ticket. Con un repositorio del equipo, un agente aparta un ticket antes de empezarlo, así que dos personas no construyen el mismo.

### Se pasa por alto una regla que escribiste {#a-rule-you-wrote-down-gets-missed}

Algunos elementos traen protecciones: pequeñas comprobaciones que rechazan un paso que rompe una regla. Las protecciones solo funcionan en Claude Code. Los demás agentes reciben las mismas reglas como texto, y un agente puede pasar por alto un texto.

## Lo que cuesta {#what-it-costs}

- La planeación te hace preguntas antes de escribir código.
- Los agentes auxiliares y las revisiones son más ejecuciones de agentes. Cuentan para tu suscripción o tu factura.
- Las reglas son más texto que tu agente lee en cada sesión.
- Los planes son más archivos en tu repositorio.

## Cuándo no lo necesitas {#when-you-do-not-need-it}

- El cambio es pequeño y lo puedes decir en una frase.
- Es una prueba que vas a tirar.
- Trabajas por tu cuenta en sesiones cortas e independientes.
- Usas un agente distinto de esos cuatro.
- Lo que tienes ya te funciona.

Si solo tienes uno de los problemas, instala solo el elemento que lo resuelve.

Sigue con [Inicio rápido](../start/quick-start.md), [Antes y después](../start/before-after.md) o [Elige un flujo de trabajo](../start/choose.md).
