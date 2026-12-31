---
title: Integración con T3 Code
summary: Deja que los agentes deleguen, pregunten y muestren su trabajo dentro de la app T3 Code
source: 926245d9524d
---

## Qué cambia para ti {#what-changes-for-you}

[T3 Code](https://t3.codes) es una app que corre tus [agentes](../start/glossary.md#runtime) de código. A una [sesión](../start/glossary.md#session) la llama hilo (thread), y le da al agente herramientas propias. Este elemento le dice al agente cuándo usarlas. No escribes nada nuevo, pero ves más:

- Las preguntas llegan como opciones en las que haces clic, con la recomendada primero.
- Los planes y el orden de las fusiones llegan como un diagrama o una tabla.
- Los auxiliares que trabajan en segundo plano, o en su propia copia del código, tienen un hilo que puedes abrir.
- Los pull requests quedan enlazados al hilo.
- Una contraseña se pide en una tarjeta privada, no en el chat.

Fuera de T3 Code no cambia nada. El agente solo lee unas líneas más en cada sesión.

## Un ejemplo {#an-example}

En T3 Code construyes a la vez dos [tickets](../start/glossary.md#ticket) de tu app de reservaciones, el botón de exportar y el archivo de reservaciones:

```text
/continue parallel 2
```

El agente muestra en un diagrama los dos tickets y el orden de las fusiones. Después inicia un auxiliar para cada uno, en una copia separada del código que crea T3 Code. Los hilos se llaman como los tickets, así que puedes abrir uno y mirar. El informe del final enlaza los dos.

## Opciones de configuración {#settings}

No hay nada que configurar, pero importa dónde lo instalas. El elemento agrega líneas a `/continue`, `/brief`, `/planning` y [Seguimiento](../items/track.md) solo cuando tienen el mismo [alcance](../start/glossary.md#scope): todos para tu usuario, o todos en el mismo repositorio.

## Funciona bien con {#works-well-with}

- [Continue](../items/continue.md) construye varios tickets a la vez, como en el ejemplo.
- [Brief](../items/brief.md) ofrece arrancar el brief terminado en un hilo nuevo.
- [Planeación](../items/planning.md) muestra el plan como un diagrama. Sigue sin cambiar código y sin iniciar hilos.
- [Escalera de modelos](../items/model-ladder.md) dice qué modelo recibe un auxiliar.

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**El agente pregunta en texto plano.** El elemento trae reglas como texto, y ninguna [protección](../start/glossary.md#guard). Di "Pregunta con la herramienta de preguntas". Pi no tiene esa herramienta, así que ahí recibes una lista numerada.

**Nada se ve distinto.** La sesión estaba abierta antes de la instalación, o no tiene herramientas de T3 Code. Inicia una nueva y pregunta "¿Qué herramientas t3-code tienes?"

**Las copias de los auxiliares siguen ahí.** El agente las deja a propósito, porque T3 Code las administra.
