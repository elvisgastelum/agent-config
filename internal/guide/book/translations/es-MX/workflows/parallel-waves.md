---
title: Construye en olas paralelas
summary: Divide el trabajo en olas de tickets que se construyen en paralelo
source: d05e890b5ec0
---

Los agentes que construyen tickets al mismo tiempo se estorban cuando uno necesita el resultado de otro, o cuando dos cambian el mismo archivo. Una ola es un grupo de tickets en el que no pasa ninguna de las dos cosas.

## Cuándo usarlo {#when-to-use-it}

Úsalo para varios tickets de una misma [épica](../start/glossary.md#epic) que cambian archivos distintos, cuando tus pruebas pueden decir si un cambio está bien.

Sáltatelo si es un solo ticket, o si la mayoría de los tickets cambian los mismos archivos. Sáltatelo también si quieres aprobar cada pull request, porque una ola fusiona los suyos. `/continue` sin nada más construye un ticket y se detiene con un pull request abierto.

## Quién hace qué {#who-does-what}

![Tres olas de tickets, cada una en main antes de que empiece la siguiente](parallel-waves.svg)

1. **Tú** planeas el trabajo con `/planning` (consulta [De la idea a los tickets](../workflows/idea-to-tickets.md)). Los tickets dicen a qué esperan y qué archivos tocan.
2. **Tú** escribes `/continue parallel-wave` en una sesión nueva (`$continue parallel-wave` en Codex).
3. **El agente** busca la siguiente ola: todos los tickets que no esperan a ninguno sin terminar. Si dos tocan el mismo archivo, el segundo pasa a una ola posterior. Antes de crear nada, te muestra las olas y el orden de fusión, así que lo puedes detener.
4. **El agente** aparta los tickets cuando tu equipo tiene un [repo de planes](../concepts/plan-repo.md), para que nadie más los empiece. A cada ticket le da su propio worktree, una segunda copia de tu repositorio, y un agente auxiliar que lo construye y abre un pull request.
5. **El agente** fusiona los pull requests de uno en uno. Antes de cada fusión actualiza la rama y vuelve a ejecutar las comprobaciones. Una ola de un solo ticket se detiene con el pull request abierto: tú lo fusionas y, si usas Kaneo, mueves el ticket a Done.
6. **El agente** explica los cambios y dice cuál es la siguiente ola. Cada ejecución construye una ola, del repositorio en el que estás. Un ticket que espera a otro de un repositorio distinto entra cuando ese otro está terminado.
7. **Tú** pruebas el resultado y vuelves a escribir el comando.

## Qué fusiona y cuándo se detiene {#what-it-merges-and-when-it-stops}

Los pull requests de una ola van a la rama `dev` si tu repositorio tiene una; si no, a la rama predeterminada, como `main`. Aun así, el pull request de una ola de un solo ticket puede apuntar a la rama predeterminada, así que revisa su destino antes de fusionarlo.

Para aprobar el trabajo antes de que llegue ahí, primero ejecuta `/brief` con el id de la épica ([Brief](../items/brief.md#an-example) muestra cómo encontrarlo) y elige la rama de la épica. Las olas se fusionan ahí, y el agente te pide tu aprobación antes de que la épica entre a `dev` o `main`.

El agente se detiene e informa cuando no puede resolver un conflicto con seguridad, cuando las comprobaciones siguen fallando o cuando una persona tiene que revisar un pull request. Esos se quedan abiertos.

## Un ejemplo {#an-example}

Ahora la exportación de reservaciones tiene cuatro tickets:

| Ticket | Espera a | Toca |
|---|---|---|
| A: leer las reservaciones de un miembro | nada | `src/bookings/export.ts` |
| B: descargar como CSV | A | `src/bookings/csv.ts`, `src/api/routes.ts` |
| C: botón de exportar | A | `web/ExportButton.tsx` |
| D: lista de exportaciones anteriores | A | `src/bookings/history.ts`, `src/api/routes.ts` |

Los demás usan A, así que es la ola 1. B, C y D solo esperan a A, pero B y D cambian `src/api/routes.ts`. Así que la ola 2 es B y C, y la ola 3 es D.

Escribes esto una vez por ola, y los pull requests de A y D los fusionas tú:

```text
/continue parallel-wave
```

## Errores comunes {#usual-mistakes}

- **Cada ticket espera al anterior.** Una cadena como base de datos, servidor, página no se puede construir en paralelo. Pon la parte compartida en un primer ticket pequeño y haz que cada uno de los demás funcione por sí solo.
- **La lista de archivos tocados está incompleta.** Entonces dos agentes cambian un archivo, y la fusión puede tener conflictos. No olvides las pruebas ni los archivos generados, como los lockfiles.
- **Empiezas más tickets de los que puedes seguir.** Una ola construye todos sus tickets a la vez, cada uno con su propio agente principal, lo que gasta muchos tokens. Mejor usa `/continue parallel 2`: construye máximo dos tickets a la vez, y pueden ser de épicas distintas.
- **Tu proyecto no tiene pruebas.** Las comprobaciones deciden cada fusión, así que un cambio que rompe algo pasa desapercibido. Construye un ticket a la vez y pruébalo tú.

## Instálalo {#install-it}

```sh
agi install planning
agi install continue
```

[Planeación](../items/planning.md) escribe los tickets, [Continue](../items/continue.md) los construye. Para `/brief`, agrega `agi install brief`. El agente necesita acceso a los pull requests, por ejemplo con `gh` de GitHub. En Codex y Pi, `agi doctor` avisa cuando falta algo necesario para iniciar agentes auxiliares. Reinicia las sesiones abiertas.
