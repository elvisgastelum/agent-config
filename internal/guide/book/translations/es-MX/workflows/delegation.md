---
title: Delega trabajo a los agentes
summary: Explícale bien la tarea a un agente para que la termine solo
source: 1bc5b8fb6fed
---

Tu sesión puede iniciar un agente auxiliar, un segundo agente, para una tarea. No ve nada de tu conversación, así que dale una tarea completa.

## Cuándo usarlo {#when-to-use-it}

Úsalo para trabajo largo que requiere poco criterio: preguntas sobre muchos archivos, pruebas copiadas de una que ya existe o un mismo cambio en muchos archivos.

Sáltatelo si describir el cambio tarda más que hacerlo. Esto déjalo en tu sesión: las decisiones de diseño, la búsqueda de la causa de un error y los cambios en cómo inician sesión los usuarios, en datos, en dinero o en código que corre en paralelo. Un agente auxiliar sí puede juntar la evidencia.

## Quién hace qué {#who-does-what}

![Tu sesión le manda un brief a un agente auxiliar y recibe un informe corto](delegation.svg)

1. **Tú** dices qué debe cumplirse al final, qué archivos importan y cómo comprobarlo. También se lo puedes dejar al agente: con la [escalera de modelos](../items/model-ladder.md) instalada, decide solo cuándo usar un agente auxiliar.
2. **El agente** escribe un brief para el agente auxiliar: objetivo, archivos, ejemplo, comprobación y largo del informe.
3. **El agente** inicia al auxiliar en el más barato de tres peldaños que pueda hacer la tarea: fast, balanced o deep.
4. **El agente** recibe unas cuantas líneas de informe del auxiliar, que trabaja solo. Lo que el auxiliar leyó no entra a tu sesión.
5. **El agente** ve los archivos cambiados, ejecuta él mismo la comprobación y le pide a otro agente que revise el cambio. Si el resultado no alcanza, intenta un peldaño más arriba. Después del peldaño más alto, hace el trabajo él mismo.
6. **Tú** lees el cambio antes de fusionarlo.

## Qué modelo hace qué {#which-model-does-what}

| Peldaño | Se usa para |
|---|---|
| fast | buscar, leer, cambios que copian un patrón |
| balanced | lógica nueva en una parte del código, revisiones de cambios con poco riesgo |
| deep | revisiones de cambios riesgosos y ediciones que balanced no pudo hacer |

De forma predeterminada, los peldaños en Claude Code, OpenCode y Pi son tres modelos de Anthropic: Haiku, Sonnet y Opus. En Codex, los tres usan el modelo de tu sesión, con esfuerzo bajo, medio o alto. Para darle ahí al peldaño fast un modelo más barato, ejecuta:

```sh
agi install model-ladder --model codex:fast=<model id>
```

## Qué ves y cuánto cuesta {#what-you-see-and-what-it-costs}

Tu runtime (el programa en el que corre tu agente) muestra la llamada con el nombre del agente auxiliar, como `ladder-read-fast`, y después su informe.

El agente auxiliar también gasta tokens y tiene que leer los archivos por su cuenta, así que una tarea pequeña cuesta más con él. Sales ganando en el trabajo largo: un modelo más barato hace la lectura, y [tu sesión se mantiene pequeña](../workflows/saving-context.md). agi no mide cuánto ahorras.

## Un ejemplo {#an-example}

La exportación de reservaciones necesita pruebas. Escribes:

```text
Pídele a un agente auxiliar que escriba las pruebas de src/bookings/export.ts.
Que copie el estilo de src/bookings/list.test.ts.
Está terminado cuando `npm test -- export` pasa y una prueba muestra
que los miembros solo reciben sus propias reservaciones.
```

El agente lo convierte en este brief:

```text
Objetivo: probar que una exportación tiene solo las reservaciones de un miembro.
Archivos: cambia solo src/bookings/export.test.ts; lee src/bookings/export.ts.
Referencia: src/bookings/list.test.ts
Criterio de terminado: con `npm test -- export` pasan los casos con reservaciones propias, con ajenas y sin ninguna.
Informe: estado, archivos cambiados, resultado de las pruebas.
Límite: 150 palabras.
```

Cuando el agente auxiliar informa que terminó, tu agente vuelve a ejecutar las pruebas: un informe es una afirmación, no una demostración.

## Errores comunes {#usual-mistakes}

- **Escribes "agrega las pruebas de las que hablamos".** El agente auxiliar no estaba ahí. Nombra el archivo, la regla y la comprobación.
- **Tomas un "terminado" como demostración.** Pide el resultado de la comprobación y los archivos cambiados.
- **Le pasas la decisión.** Para "¿por qué los miembros ven reservaciones ajenas?", deja que un agente auxiliar junte el código y decide tú la causa.
- **Pides el modelo más potente por si acaso.** La mayor parte de la lectura y el copiado funciona en el peldaño fast, y el agente sube cuando hace falta.

## Instálalo {#install-it}

```sh
agi install model-ladder
```

La [escalera de modelos](../items/model-ladder.md) trae los agentes auxiliares y sus reglas. En Codex y Pi, ejecuta después `agi doctor`: te dice si todavía no pueden iniciar agentes auxiliares. Reinicia las sesiones abiertas.
