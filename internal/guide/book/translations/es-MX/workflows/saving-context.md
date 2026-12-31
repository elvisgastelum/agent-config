---
title: Ahorra contexto
summary: Mantén pequeña la sesión para que el agente siga razonando bien
source: 46bcef969f39
---

El contexto es todo lo que guarda tu sesión: tus mensajes, los archivos que leyó el agente, la salida de los comandos. Este flujo de trabajo lo mantiene pequeño, para que el agente no pierda de vista lo que decidiste.

## Cuándo usarlo {#when-to-use-it}

Úsalo en cualquier sesión con archivos largos, registros o salidas de pruebas, y en trabajos que llevan más de un ticket.

Sáltatelo si es una pregunta corta o un cambio pequeño en archivos que podrías leer en unas cuantas pantallas. Ahí, mandar fuera el trabajo cuesta más de lo que ahorra.

## Quién hace qué {#who-does-what}

![Leer en una sola sesión la llena; mandar fuera las lecturas largas deja espacio libre](saving-context.svg)

1. **Tú** le das al agente una ruta o una pregunta. No pegues registros completos.
2. **El agente** manda las lecturas largas a un agente auxiliar, que responde en unas cuantas líneas. Consulta [Delega trabajo a los agentes](../workflows/delegation.md).
3. **El agente** lee él mismo solo las líneas que está por cambiar.
4. **Tú** tomas las decisiones. Cuando una sesión posterior necesite una, pídele al agente que la guarde en el ticket o en el plan.
5. **Tú** abres una sesión nueva para el siguiente ticket y dices cuál es. La sesión nueva lee el ticket, no la conversación anterior.

## Por qué una sesión larga empeora {#why-a-long-session-gets-worse}

Un modelo no recuerda nada entre un paso y otro. Tu runtime, el programa en el que corre tu agente, le vuelve a mandar la sesión completa cada vez. Así que todo lo que el agente leyó una vez se procesa otra vez en cada paso posterior.

Además, la única decisión que importa queda entre miles de líneas que no importan, y es más fácil pasarla por alto.

Cuando la sesión se llena, el runtime reemplaza su parte más vieja con un resumen. Ese resumen puede perder detalles que habías acordado.

## Qué ves y cuánto cuesta {#what-you-see-and-what-it-costs}

Ves llamadas a agentes auxiliares como `ladder-read-fast` y sus respuestas cortas.

En Claude Code también puedes ver una lectura rechazada. Una [protección](../concepts/guards.md) impide que tu sesión lea completo un archivo de 350 líneas o más. No es un error: el agente entonces manda a un agente auxiliar o lee solo una parte. Puedes cambiar el límite, por ejemplo con `agi install model-ladder --min-lines 500`.

Los demás runtimes tienen las reglas, pero no la protección, así que recuérdaselo al agente cuando lea archivos largos completos.

Los agentes auxiliares también gastan tokens, normalmente en un modelo más barato, y una sesión nueva tiene que volver a leer algunas cosas. agi no mide cuánto ahorras.

## Un ejemplo {#an-example}

Las pruebas de la exportación de reservaciones fallan con 2000 líneas de salida. Guardas la salida en un archivo:

```sh
npm test > test.log 2>&1
```

Luego escribes:

```text
Fallan las pruebas de la exportación. La salida está en test.log.
Pídele a un agente auxiliar que diga cada prueba que falló y su primer error.
```

El agente auxiliar responde en una línea:

```text
export.test.ts "solo reservaciones propias": se esperaban 2 filas, llegaron 5 (src/bookings/export.ts:42)
```

El agente lee las líneas alrededor de la 42, descubre que falta el filtro por miembro, lo corrige y vuelve a ejecutar esa prueba. Las 2000 líneas nunca entraron a tu sesión.

Para el siguiente ticket abres una sesión nueva y escribes `/continue` con su id (`$continue` en Codex).

## Errores comunes {#usual-mistakes}

- **Pegas un registro completo.** Guárdalo en un archivo y da la ruta.
- **Mantienes una sesión durante días porque "ya sabe todo".** También carga todos los registros viejos y todos los intentos fallidos. Abre una sesión nueva para cada ticket.
- **Abres una sesión nueva antes de que se guarde algo.** No sabe nada de la anterior. Primero pídele al agente que escriba en el ticket o en el plan lo que decidiste.
- **Dejas que el agente cambie código solo con base en el resumen de un agente auxiliar.** Un resumen puede estar mal. Pídele al agente que primero lea las líneas exactas.

## Instálalo {#install-it}

```sh
agi install model-ladder
```

[Escalera de modelos](../items/model-ladder.md) trae los agentes auxiliares, las reglas y, en Claude Code, la protección. Reinicia las sesiones que ya estén abiertas.

Para conservar las decisiones entre sesiones, agrega [Planeación](../items/planning.md) con `agi install planning`. El comando `/continue` viene con `agi install continue`. Para una épica completa, un grupo de tickets, [Brief](../items/brief.md) prepara el texto con el que arranca una sesión nueva.
