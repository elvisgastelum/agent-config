---
title: Da seguimiento al trabajo en equipo
summary: Muestra al equipo quién hace qué y qué está terminado
source: d2bc4b27a654
---

En un equipo, dos personas pueden empezar el mismo trabajo, y nadie sabe bien qué está terminado. Guarda el avance de tus planes en un solo lugar que todos lean.

## Cuándo usarlo {#when-to-use-it}

Úsalo cuando varias personas construyen los [tickets](../start/glossary.md#ticket) de un [plan](../start/glossary.md#plan). Sáltatelo si trabajas por tu cuenta, o si es un solo cambio pequeño.

## Elige un lugar {#choose-one-place}

El elemento [Seguimiento](../items/track.md) define dónde se guarda el avance. Elige un lugar con `--tracking <mode>`.

| Modo | Dónde se guarda el avance | Para |
|---|---|---|
| `solo` (predeterminado) | En el propio plan, sin responsables | Solo tú |
| `shared` | Los planes en el repositorio de código; el estado y el responsable salen de las ramas y los pull requests del servidor de git | Un equipo con un repositorio |
| `plan-repo` | Un repositorio de git aparte del equipo, el [repo de planes](../start/glossary.md#plan-repo), del que agi trae y al que sube los cambios por sí solo | Un equipo con varios repositorios |
| `kaneo` | Un tablero web de Kaneo, donde los agentes leen y escriben tickets | Un equipo que trabaja en un tablero |

Para `kaneo`, ejecuta `agi install track --tracking kaneo --url <address>`.

Para `plan-repo`, una persona crea el repo de planes y conecta cada repositorio de código a él. [Repo de planes](../concepts/plan-repo.md#set-it-up) muestra los pasos, y lo que cambia en el día a día:

- Ves quién tiene cada ticket con `agi run claim`. La tabla de `agi run plan progress` muestra el estado, pero no el responsable.
- El agente [aparta](../start/glossary.md#claim) un ticket antes de empezarlo. Gana el primer apartado que llega al repo de planes, así que dos personas no pueden tener el mismo.
- `/continue` aparta por sí solo, y ofrece solo los tickets del repositorio en el que estás.
- Nadie hace commit de un plan ni lo sube a mano.

## Quién hace qué {#who-does-what}

Estos pasos son para `shared`.

![Un ticket pasa de pendiente (todo) a en curso (in progress) cuando el agente sube una rama, y a terminado (done) cuando fusionas el pull request](team-tracking.svg)

1. **Tú** haces el plan con `/planning` (en Codex, las acciones empiezan con `$`, como `$planning`).
2. **Tú** lo compartes. Haz commit de la carpeta del plan, o ejecuta `agi run plan publish --plan 12-2026/bookings-export`. Eso hace commit solo de esa carpeta y sube tu rama. Se niega cuando otros archivos tienen cambios sin commit. Después, las demás personas del equipo hacen pull.
3. **Tú** revisas antes de tomar un ticket, con `agi run plan progress --plan 12-2026/bookings-export`. No cambia nada.
4. **Tú** le avisas a tu equipo qué ticket libre tomas, y escribes `/continue <ticket id>`. En `shared` no hay apartados: mientras no se suba tu rama, nadie ve que ya empezaste.
5. **El agente** crea una rama cuyo nombre empieza con el id del ticket, construye y abre un pull request. Su texto tiene una línea `Plan:` con el id del ticket y el plan. Deja esa línea: con ella agi encuentra el pull request.
6. **Tú** revisas y fusionas. El ticket aparece entonces como terminado.

El estado sale de lo que hay en el servidor de git:

- `todo`: no hay rama, y no hay ningún pull request salvo uno que se cerró sin fusionar.
- `in_progress`: hay una rama `<ticket id>/...` o un pull request abierto del ticket.
- `done`: hay un pull request fusionado del ticket.

El responsable es el autor del pull request. Una rama sin pull request muestra `-`. Para leer pull requests, agi necesita la herramienta de tu servidor de git, instalada y con la sesión iniciada: `gh` para GitHub, `glab` para GitLab o `tea` para Gitea. Para las dos últimas, un [repo de planes](../concepts/plan-repo.md#settings-of-the-team) tiene que decir qué tipo de servidor es. Sin la herramienta, agi avisa, ningún ticket aparece como terminado y ninguno tiene responsable.

## Un ejemplo {#an-example}

Quieres tomar un ticket de la exportación de reservaciones. Ejecutas:

```sh
agi run plan progress --plan 12-2026/bookings-export
```

```output
plan 12-2026/bookings-export: progress from git
ticket          tracker  title                     status       owner  source
--------------  -------  ------------------------  -----------  -----  ------
1mb4kck6362vsz  -        Botón de exportar         done         ana    git
1mb4kck6yc2304  -        Archivo de reservaciones  in_progress  -      git
```

Ana terminó el botón. Alguien subió una rama para el archivo sin pull request, así que no aparece responsable. Antes de empezar, le preguntas a tu equipo quién fue.

## Errores comunes {#usual-mistakes}

- **Llevas una segunda lista en una hoja de cálculo o en el chat.** Las dos pronto dejan de coincidir. Quédate solo con el lugar que elegiste.
- **Renombras la rama y ya no empieza con el id del ticket.** El ticket sigue en `todo` hasta que haya un pull request. Deja el id ahí.
- **Nunca haces commit del plan ni lo subes.** Tu equipo no lo ve. Compártelo justo después de la planeación.
- **Empiezas sin revisar ni avisar al equipo.** Primero mira el avance y luego di qué vas a tomar.

## Instálalo {#install-it}

En la raíz de tu repositorio:

```sh
agi install track --tracking shared --project .
```

Escribe un bloque de reglas en el archivo de instrucciones de cada agente, y `tracking` en `.plans/settings.json`. Haz commit de esos archivos.

Cada persona del equipo, tú también, necesita además la [Planeación](../items/planning.md), que escribe los tickets, y [Continue](../items/continue.md), que los construye:

```sh
agi install planning
agi install continue
```

Reinicia las sesiones que ya estaban abiertas.
