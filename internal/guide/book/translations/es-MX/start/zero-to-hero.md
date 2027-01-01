---
title: De cero a experto
summary: Sigue una idea desde la primera nota hasta un pull request fusionado
source: 4b86b896a750
---

Vas a seguir una idea, "Deja que los miembros exporten sus reservaciones", desde esa frase hasta un
pull request fusionado. Un pull request es un cambio propuesto que otros pueden revisar. Fusionado
quiere decir que ya forma parte del proyecto.

La app es pequeña: los miembros reservan cosas. Trabajas en tres sesiones. Una sesión es una
conversación con tu agente. La primera planea y las otras dos construyen.

![El camino de una idea a un pull request fusionado, en tres sesiones](zero-to-hero.svg)

Las sesiones no comparten nada más que el plan, una carpeta en tu repositorio.

## Lo que necesitas {#what-you-need}

Necesitas un repositorio de git en GitHub y el comando de GitHub, `gh`, con tu sesión iniciada. El
agente lo usa para abrir pull requests y para ver si alguno ya se fusionó.

También necesitas cuatro elementos:

| Elemento | Lo que hace aquí |
|---|---|
| [model-ladder](../items/model-ladder.md) | Agentes que leen, escriben y revisan, con el trabajo simple en modelos más baratos |
| [planning](../items/planning.md) | La entrevista y los tickets. Un ticket es una parte del trabajo |
| [continue](../items/continue.md) | Construye los tickets |
| [commit](../items/commit.md) | Títulos de commit de una línea. Un commit es un paso guardado en git |

Una línea los instala:

```sh
agi install model-ladder && agi install planning && agi install continue && agi install commit
```

`agi install` instala un elemento a la vez y pregunta antes de cambiar archivos. Si tu shell no
conoce `&&`, ejecuta los cuatro comandos uno por uno. Después reinicia tu agente, para que cargue los
elementos.

En Codex, los agentes de `model-ladder` conservan tu modelo. Piensan menos en el trabajo simple y
más en el difícil.

### Cómo iniciar una acción {#how-to-start-an-action}

`planning` y `continue` son acciones: solo tú las inicias, al escribir su nombre en el agente.

| Agente | Escribe |
|---|---|
| Claude Code, OpenCode y Pi | `/planning`, `/continue` |
| Codex | `$planning`, `$continue` |

Esta página usa `/`.

## Planéalo {#plan-it}

### 1. Di la idea {#1-say-the-idea}

**Escribes** `/planning feat Deja que los miembros exporten sus reservaciones`. `feat` es el tipo de
plan: un comportamiento nuevo. Los otros son fix, ticket, epic y project. Lo puedes omitir: el agente
lo deduce.

**Qué pasa**: el agente ejecuta
`agi run plan new feat bookings-export "Deja que los miembros exporten sus reservaciones"`. agi crea la
carpeta del plan y responde.

**Ves** esto, con la ruta abreviada:

```output
created 12-2026/bookings-export in ~/shop/.plans/12-2026/bookings-export (tracker store, ids BOE-...)
```

La línea dice que se creó el plan y dónde quedó. `12-2026/bookings-export` es el id del plan: mes y
nombre. Lo usas más adelante. El tuyo lleva tu mes. El id de cada ticket empieza con `BOE`, tres
letras del nombre.

**Por qué**: el plan está en el disco desde el primer minuto, así que nada depende de la memoria del
agente. La planeación no cambia código. En Claude Code, una protección rechaza cualquier cambio de
archivos fuera de `.plans`. En los demás agentes lo dicen las instrucciones, y nada detiene al agente
si no las sigue.

### 2. Responde las preguntas {#2-answer-the-questions}

**Escribes** o eliges una respuesta para cada pregunta. Puedes saltarte una: el agente toma su
recomendación y lo deja anotado.

**Qué pasa**: el agente investiga los datos por su cuenta, como lo que ya existe en el código. A ti
solo te pregunta por las decisiones, en rondas. Cada pregunta trae una respuesta recomendada y la
razón. Un ejemplo: "¿CSV o PDF? Recomiendo CSV, porque los miembros lo pueden abrir en una hoja de
cálculo."

**Ves** las preguntas. También puedes consultar las decisiones en cualquier momento, en una segunda
terminal en el mismo repositorio:

```sh
agi run query --plan 12-2026/bookings-export "SELECT topic, answer, why, decided_by FROM decisions"
```

```output
topic    answer                why                                 decided_by
-------  --------------------  ----------------------------------  --------------
format   CSV                   Se abre en una hoja de cálculo      user
address  /bookings/export.csv  Junto a la página de reservaciones  recommendation
```

En este ejemplo elegiste la respuesta de la primera pregunta y te saltaste la segunda. `agi run query`
consulta el plan con SQL, el lenguaje de las bases de datos. No necesitas saberlo: el agente lo sabe.

**Por qué**: cada pregunta abierta recibe respuesta antes de que haya código. Un agente que tiene que
adivinar construye muy rápido lo que no era. La razón también se guarda, así que dentro de medio año
todavía la sabes.

### 3. Cierra los huecos {#3-close-the-gaps}

**Escribes** respuestas y nada más.

**Qué pasa**: el agente le manda el plan a un revisor, otro agente con el modelo más potente, que
busca lo que falta: huecos, riesgos y contradicciones. Un hueco se convierte en una pregunta para ti.
La ronda se repite hasta que una revisión no encuentra nada nuevo.

**Ves** más preguntas. Un ejemplo: "¿Quién puede exportar? Las reservaciones tienen datos personales.
Recomiendo que solo el miembro, y solo las suyas."

**Por qué**: ahora un hueco cuesta una pregunta. Después cuesta un ticket, o una fuga de datos.

### 4. Lee los tickets {#4-read-the-tickets}

**No escribes** nada al principio. Lees y dices lo que está mal.

**Qué pasa**: un agente planificador divide el trabajo en tickets y un revisor los revisa. Cada ticket
se vuelve un pull request. Cada uno tiene un criterio de terminado: una comprobación que puede hacer
una prueba o una persona. Los tamaños son P1, P2, P3 y P5. Lo que sea más grande se divide.

**Ves** los tickets:

| Ticket | Criterio de terminado | Archivos que cambia |
|---|---|---|
| Leer las reservaciones de un miembro | Una prueba con dos miembros muestra solo las filas de quien pregunta | `list.ts` y su prueba |
| Descargar las reservaciones como CSV | Una prueba descarga `/bookings/export.csv` y encuentra una fila por reservación; sin iniciar sesión recibe un error | `export.ts`, su prueba y `routes.ts` |
| Agregar el botón de exportar | Una prueba encuentra un botón que abre `/bookings/export.csv`; un miembro sin reservaciones no ve ningún botón | `bookings.tsx` y su prueba |

**Por qué**: "la exportación funciona bien" no se puede comprobar; "una fila por reservación" sí. El
agente que construye el ticket no vio nada de tu conversación. Estas líneas son lo que sabe.

### 5. Lee las olas {#5-read-the-waves}

**No escribes** nada.

**Qué pasa**: el plan dice qué ticket espera a cuál. Con eso, agi calcula las olas. Una ola es un grupo
de tickets que pueden empezar juntos.

**Ves** las olas. Este comando las muestra:

```sh
agi run query --plan 12-2026/bookings-export "SELECT wave, id, title FROM waves JOIN tickets ON id = ticket_id ORDER BY wave, tickets.rowid"
```

```output
wave  id         title
----  ---------  ------------------------------------
1     BOE-7RB4N  Leer las reservaciones de un miembro
2     BOE-K2X9T  Descargar las reservaciones como CSV
2     BOE-7K2MX  Agregar el botón de exportar
```

El primer ticket va solo: los otros dos necesitan su resultado. Los dos de la ola 2 cambian archivos
distintos, y ambos conocen la dirección por las decisiones, así que se pueden construir en paralelo.

El informe termina con esta línea y el agente se detiene:

```output
Planning done. Start the work in a fresh session: /continue.
```

Dice que la planeación terminó y que empieces el trabajo en una sesión nueva.

**Por qué** se detiene: un plan no es permiso para construir. Primero lo lees tú.

## Construye el primer ticket {#build-the-first-ticket}

### 6. Inicia una sesión nueva {#6-start-a-fresh-session}

**Escribes** `/clear` en Claude Code, o cierras la sesión y abres una nueva. En la nueva escribes
`/continue`.

**Qué pasa**: el agente encuentra el plan en `.plans` y muestra los tickets que pueden empezar. Tú
eliges el primero. Si das su id te saltas ese paso: `/continue BOE-7RB4N`. El agente marca el
ticket como en curso, crea una rama con el nombre del ticket y escribe el código con sus pruebas. Una
rama es una línea de trabajo aparte en git.

**Ves** que el ticket avanza. En una segunda terminal, ejecuta esto:

```sh
agi run plan progress --plan 12-2026/bookings-export
```

```output
plan 12-2026/bookings-export: progress from local
ticket     tracker  title                                 status       owner  source
---------  -------  ------------------------------------  -----------  -----  ------
BOE-7RB4N  -        Leer las reservaciones de un miembro  in_progress  -      local
BOE-K2X9T  -        Descargar las reservaciones como CSV  todo         -      local
BOE-7K2MX  -        Agregar el botón de exportar          todo         -      local
```

La columna del estado dice "in_progress" cuando un ticket está en curso y "todo" cuando está pendiente.

**Por qué** una sesión nueva: la entrevista llenó la anterior. Una nueva lee solo el ticket, así que
se mantiene enfocada. En Claude Code además es obligatorio: la protección de planeación sigue activa
hasta que termina la sesión.

### 7. Deja que otro agente lo revise {#7-let-another-agent-review-it}

**No escribes** nada.

**Qué pasa**: un segundo agente, que no escribió el código, lee el cambio y busca fallas. El que
construyó las corrige y ejecuta las comprobaciones del proyecto. El riesgo del cambio decide quién
revisa. Un cambio de textos o de pruebas recibe un modelo intermedio. Un cambio de comportamiento que
usa otro código recibe el más potente, igual que uno que toca datos personales, inicios de sesión o
dinero.

**Ves** un agente trabajando en la sesión. El informe final muestra las comprobaciones y sus
resultados.

**Por qué**: quien escribió el código pasa por alto lo mismo dos veces.

### 8. Fusiona el pull request {#8-merge-the-pull-request}

**No escribes** nada. Lees el pull request en GitHub y lo fusionas. Ese clic es tuyo; aquí el agente no
lo hace.

**Qué pasa**: antes de que lo leas, el agente hace commit, sube la rama a GitHub, abre el pull request
y se detiene. El pull request menciona el ticket y el plan en su primera línea.

**Ves** la dirección del pull request, que te da el agente. El ticket se queda en `in_progress` hasta
que el siguiente `/continue` ve que el pull request está fusionado. Entonces pasa a `done`.

**Por qué**: el primer ticket es la base de los otros. Es el mejor momento para revisar con cuidado.

## Construye dos tickets a la vez {#build-two-tickets-at-once}

### 9. Inicia los dos {#9-start-both}

**Escribes** `/continue parallel 2` en una sesión nueva. Eso significa hasta dos tickets a la vez. Sin
número son hasta cuatro.

**Qué pasa**: el agente primero marca como terminado el ticket fusionado y después toma la siguiente
ola. Cada ticket recibe un worktree junto a tu repositorio, en `shop-worktrees`. Un worktree es una
segunda carpeta con su propia copia de los archivos. Cada ticket también tiene su propio agente, su
propia revisión y su propio pull request.

**Ves** los tickets y el orden en que el agente los va a fusionar.

**Por qué**: cada agente trabaja en su propia carpeta, así que no se pueden sobrescribir entre sí. Por
la misma razón, el plan dice qué archivos cambia cada ticket: dos tickets que cambian el mismo archivo
no se construyen al mismo tiempo.

### 10. Una fusión después de la otra {#10-one-merge-after-the-other}

**No escribes** nada.

**Qué pasa**: esto es distinto del paso 8. Aquí el agente sí fusiona, un pull request a la vez. En cada
uno trae lo más nuevo de main, la rama de la que todos parten. Vuelve a ejecutar las comprobaciones,
espera las de GitHub, fusiona, marca el ticket como terminado y borra el worktree. La descarga va
primero y el botón después, porque un botón sin descarga no funcionaría.

**Ves** una tabla al final: ticket, pull request, estado.

**Por qué** las comprobaciones se ejecutan otra vez: la primera fusión cambió main. Dos cambios que
funcionan por separado pueden fallar juntos, incluso sin conflicto.

¿Quieres fusionar tú? Protege la rama main en GitHub para que exija una revisión. Así el agente se
detiene ahí y deja abiertos los pull requests. O usa `/continue`, un ticket a la vez.

## Mira lo que falta {#look-at-what-is-left}

### 11. Lee el plan otra vez {#11-read-the-plan-again}

**Escribes** esto en una terminal:

```sh
agi run plan progress --plan 12-2026/bookings-export
```

**Qué pasa**: tu rama main ya tiene la exportación, y `.plans/12-2026/bookings-export` todavía tiene el
plan. agi lee el plan y muestra sus tickets.

**Ves** todos los tickets terminados:

```output
plan 12-2026/bookings-export: progress from local
ticket     tracker  title                                 status  owner  source
---------  -------  ------------------------------------  ------  -----  ------
BOE-7RB4N  -        Leer las reservaciones de un miembro  done    -      local
BOE-K2X9T  -        Descargar las reservaciones como CSV  done    -      local
BOE-7K2MX  -        Agregar el botón de exportar          done    -      local
```

Todo está en la carpeta del plan como pequeños archivos de texto: datos, decisiones con su razón,
huecos y tickets. Un archivo, `plan.sqlite`, es una copia de trabajo que git ignora.

agi no borra un plan cuando termina el trabajo. Para guardarlo con el código, publícalo. Esto hace un
commit solo con el plan, en la rama en la que estás, y lo sube a GitHub. Primero haz commit de tus
otros cambios, o agi se niega:

```sh
agi run plan publish --plan 12-2026/bookings-export
```

```output
published plan 12-2026/bookings-export: commit 052e444 with 16 changed files, pushed to origin main
```

La línea dice que el plan se publicó en un commit y que se subió a main. Si tu rama main está
protegida, publica desde otra rama y abre un pull request para ella.

**Por qué**: el próximo año alguien va a preguntar por qué la exportación es un archivo CSV. La
respuesta está en el plan.

## Cuando no sale así {#when-it-does-not-go-like-this}

- Un agente no logra terminar su ticket: ese ticket se deja fuera y los demás se fusionan. Lee el
  informe, decide y vuelve a iniciar `/continue <ID>` con el id del ticket.
- Durante las fusiones dos ramas chocan y el agente no está seguro, o las comprobaciones siguen
  fallando: se detiene y deja el resto abierto.
- Trabajas sin `gh`: el agente no puede ver que un pull request ya se fusionó. Muestra el comando que
  marca el ticket como terminado y tú lo ejecutas.
- Tu equipo usa Kaneo, un tablero de tickets: con el elemento [track](../items/track.md) en el modo
  `kaneo`, los tickets van ahí. El camino es el mismo.
- Tu equipo tiene varios repositorios: con un [repo de planes](../concepts/plan-repo.md), el plan está
  en un repositorio propio. agi lo comparte, así que tú no lo publicas, y el agente aparta cada ticket
  antes de construirlo.

## Cuando la idea es más grande {#when-the-idea-is-bigger}

Una épica es un resultado que necesita muchos tickets. Agrega un elemento:

```sh
agi install brief
```

En una sesión nueva, `/brief <epic>` revisa lo que falta, te pregunta cómo ejecutar la épica y escribe
un brief: un texto que pegas en otra sesión nueva, que trabaja ola tras ola. Consulta
[Brief](../items/brief.md).

También lo puedes hacer ola por ola, sin un brief: `/continue parallel-wave` construye la siguiente
ola de una épica y explica el resultado.

## A dónde ir después {#where-to-go-next}

- [La planeación a detalle](../workflows/idea-to-tickets.md)
- [Cómo dividir el trabajo en olas paralelas](../workflows/parallel-waves.md)
- [Cómo encargarle una tarea a un agente](../workflows/delegation.md)

Un cambio pequeño no necesita nada de esto. Para cualquier otra tarea, ve a
[Elige un flujo de trabajo](../start/choose.md).
