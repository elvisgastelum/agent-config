---
title: De las solicitudes a los sprints
summary: Lleva una solicitud hasta un sprint, con una especificación escrita y sus tickets
source: 2e1a1f4eb258
---

Muchas veces el trabajo se hace semanas después de que alguien lo pidió. En el camino se puede perder qué se pidió y por qué.

## Cuándo usarlo {#when-to-use-it}

Úsalo en equipos donde alguien pide cosas, alguien decide y el trabajo va en sprints: periodos fijos de días. Para un trabajo que puedes describir tú, basta con [planear](../workflows/idea-to-tickets.md). Si tu equipo no tiene sprints, sáltate la parte del sprint.

## Quién hace qué {#who-does-what}

![Una solicitud se convierte en un PRD, después en tickets y después en parte de un sprint, y la regla R1 se ve en cada paso](requests-to-sprints.svg)

Un PRD es una página que dice qué debe hacer un cambio y por qué, antes de que alguien planee cómo. Tiene las palabras de quien lo pidió, el problema y por qué ahora, reglas numeradas (R1, R2 ...) con un ejemplo cada una, lo que queda fuera del alcance y las preguntas abiertas.

Los PRD, las páginas de sprints y los planes viven en un [repo de planes](../concepts/plan-repo.md), que una persona [configura](../concepts/plan-repo.md#set-it-up) primero. Sin él, `/prd` y `/sprint` se detienen y nombran el comando `agi run plan repo connect`. El formato de un PRD y de una página de sprint está en español.

1. **Tú** escribes `/prd web` y pegas la solicitud. En Codex, las acciones empiezan con `$`, como `$prd web`. `web` es el id del producto.
2. **El agente** pregunta por lo que falta, máximo cuatro preguntas a la vez, cada una con una respuesta recomendada. Escribe el PRD, numerado como `PRD-WEB-001`. agi lo comparte con el equipo, también los borradores.
3. **El agente** marca el PRD como listo solo cuando `agi run prd check` pasa y una revisión ya buscó huecos y contradicciones. La comprobación pide, entre otras cosas, un ejemplo para cada regla y ninguna pregunta abierta que bloquee alguna regla.
4. **Tú** lees las reglas. Una comprobación no puede saber si una regla es correcta.
5. **Tú** escribes `/planning PRD-WEB-001`. El comando rechaza un borrador.
6. **El agente** le da a cada regla al menos un ticket, cuyo criterio de terminado nombra la regla, como `(R1)`. La planeación nunca cambia el PRD. Un hueco regresa a ti como pregunta. Esto funciona cuando `prd` y `planning` están instalados en el mismo [alcance](../concepts/scopes.md).
7. **Tú** escribes `/sprint plan`.
8. **El agente** pide la capacidad en puntos hasta que haya tres sprints cerrados. Después toma el promedio de los últimos tres. Los puntos salen del tamaño de los tickets: `P3` son 3 puntos. Recomienda los PRD listos que caben.
9. **Tú** eliges. **El agente** crea la página del sprint y mete los tickets. Solo cuentan los tickets que están en un plan del repo de planes, no uno que solo esté en un tablero de [Kaneo](../start/glossary.md#kaneo).

`/sprint status` informa en cualquier momento y no cambia nada. `/sprint close` registra cuántos puntos se terminaron, marca como entregados los PRD cuyas reglas ya están todas en producción y escribe un resumen para quienes lo pidieron. Los tickets sin terminar esperan hasta que el siguiente sprint los tome.

Para cambiar un PRD después, escribe `/prd PRD-WEB-001`. Las reglas conservan sus números.

## Un ejemplo {#an-example}

Soporte dice: "Cada mes los miembros nos piden una lista de sus reservaciones." Escribes `/prd web`. Una regla del resultado:

```text
### R1
**Sin reservaciones canceladas**

El archivo tiene las reservaciones del miembro, sin las canceladas.
Ejemplo: Ana tiene 3 reservaciones, 1 de ellas cancelada. Su archivo tiene 2 filas.
```

`Ejemplo:` marca el ejemplo de una regla. `agi run prd check` pasa. `/planning PRD-WEB-001` crea, entre otros, el ticket "Archivo de reservaciones", de tamaño `P3`, con "una prueba exporta 2 filas para un miembro con 3 reservaciones, 1 cancelada (R1)".

Escribes `/sprint plan` y das una capacidad de 10 puntos. Los tickets del PRD, "Botón de exportar" (`P2`) y "Archivo de reservaciones" (`P3`), suman 5 puntos, así que caben.

## Errores comunes {#usual-mistakes}

- **Escribes cómo construirlo.** Escribe lo que se debe cumplir. Cómo construirlo se decide en la planeación.
- **Una regla no tiene un ejemplo que se pueda comprobar.** Da un caso con valores concretos y el resultado que esperas.
- **Cambias el alcance en un ticket.** Mejor cambia el PRD, con `/prd` y su número.
- **Llenas el sprint hasta el último punto cuando tu estimación todavía es nueva.** Deja espacio. El formato de la página de sprint deja un 25% libre para trabajo no planeado.

## Instálalo {#install-it}

```sh
agi install planning
agi install prd
agi install sprint
```

Instala solo los que necesites. Consulta [PRD](../items/prd.md), [Sprints](../items/sprint.md) y [Planeación](../items/planning.md). Reinicia las sesiones que ya estaban abiertas.
