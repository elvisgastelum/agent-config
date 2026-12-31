---
title: Seguimiento
summary: Elige dónde vive el avance, desde notas solo para ti hasta un repo del equipo o Kaneo
source: f488d42b36ad
---

## Qué cambia para ti {#what-changes-for-you}

Eliges una sola vez dónde se guarda el estado de tus [tickets](../start/glossary.md#ticket), y tus agentes respetan ese lugar. Sin el elemento, un agente puede buscar tickets en un tablero que no usas, o llevar una segunda lista.

| Modo | Dónde está el estado | Para |
|---|---|---|
| `solo` | En el [plan](../start/glossary.md#plan), en `.plans`. Es el valor predeterminado. | Solo tú |
| `shared` | Los planes van en commits junto con el código. El estado sale de las ramas y los pull requests. | Un equipo con un repositorio |
| `plan-repo` | En el [repo de planes](../concepts/plan-repo.md), un solo repositorio de git para los planes del equipo | Un equipo con varios repositorios |
| `kaneo` | En un tablero de [Kaneo](../start/glossary.md#kaneo) | Un equipo que trabaja en un tablero así |

Todos los modos agregan reglas al archivo de instrucciones de tu agente. Dos modos traen más:

- `plan-repo` agrega el [servidor MCP](../items/mcp-server.md) de agi y, en Claude Code, hooks que le muestran a tu agente la [bandeja de entrada](../start/glossary.md#inbox): lo que cambió tu equipo.
- `kaneo` agrega una [skill](../start/glossary.md#skill) para trabajar con tickets, un agente auxiliar barato que los guarda y el servidor MCP de Kaneo. En ese inicias sesión desde tu agente, no desde agi.

## Un ejemplo {#an-example}

Tu app de reservaciones tiene dos repositorios, `web` y `api`. Eliges el repo de planes para todo tu trabajo:

```sh
agi install track --tracking plan-repo
```

Si el repositorio en el que estás todavía no está conectado, agi dice cuál es el siguiente paso: aplicó los cambios, hay que reiniciar las sesiones y conectar el repositorio al repo de planes de tu equipo. Salida abreviada, con saltos de línea agregados:

```output
Applied 5 change(s). Restart running agent sessions to load them.
agent-config: next: ~/bookings/web has no plan repo yet,
  so its plans stay in .plans. Connect it to the one of your
  team: agi run plan repo connect <remote> --product <id>
```

Más tarde inicias una [sesión](../start/glossary.md#session) de Claude Code en `web`. Tu agente ya tiene las novedades, porque un hook le dio este texto: un bloqueo y una decisión. Abreviado, con saltos de línea agregados:

```output
Team inbox: 1 blocker, 1 decision

Blockers
- ticket 1mb4kck6362vsz in plan 12-2026/bookings-export
  is blocked by ticket 1mb4kck6yc2304
  of git.example.com/team/api, which is not started,
  claimed by ben. 1mb4kck6362vsz is yours.

Decisions
- decision 943057361448603172 by ben
  in plan 12-2026/bookings-export, for the whole plan
  question: "¿El archivo incluye las reservaciones canceladas?"
  answer: "No"
```

Te dice que tu botón de exportar está esperando el archivo de Ben.

## Opciones de configuración {#settings}

**El modo.** Cámbialo con el mismo comando y otro modo. agi quita lo que el modo nuevo no necesita. `kaneo` además pide la dirección de tu tablero:

```sh
agi install track --tracking kaneo --url https://kaneo.example.com
```

El modo puede estar en tres lugares, y gana el que está más abajo en esta lista:

1. Para ti, en todos lados: `agi install track --tracking <mode>`.
2. Para todos en un repositorio: el mismo comando con `--project .`, que escribe `.plans/settings.json`. Haz commit de ese archivo.
3. Para ti, en un repositorio: el archivo `.plans/settings.local.json`, que git ignora.

**La bandeja de entrada.** Eliges cuándo la ve Claude Code: con cada prompt (`deltas`, el valor predeterminado), solo al inicio (`session-start`), en algunos momentos, como después de un apartado, un commit o un pull request nuevo (`checkpoints`), o nunca (`off`).

También hay un menú: ejecuta `agi` solo en una terminal y abre Configuration (Configuración). La pestaña Global tiene el modo y la bandeja de entrada, y la pestaña Repository (repositorio) tiene los lugares 2 y 3.

## Funciona bien con {#works-well-with}

[Planeación](../items/planning.md) escribe los tickets, y [Continue](../items/continue.md) los construye. En un repo de planes, los dos siguen sus reglas cuando tienen el mismo [alcance](../start/glossary.md#scope) que este elemento. Consulta [Da seguimiento al trabajo en equipo](../workflows/team-tracking.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**Elegiste `plan-repo`, pero los planes nuevos siguen yendo a `.plans`.** El modo dice cómo trabajan tus agentes. Cuál es el repo de planes lo dice una segunda opción de configuración. [Conecta el repositorio](../concepts/plan-repo.md#set-it-up).

**Un repositorio hace otra cosa.** Tiene su propio modo en `.plans/settings.json`, y ese gana.

**Claude Code no muestra la bandeja de entrada.** Reinicia la sesión. Un elemento con `--project` no trae los hooks: instala `track` también para tu usuario.

**Tenías el elemento `kaneo`.** Ahora es el modo `kaneo`, y una actualización lo cambia sola. Si nunca habías elegido un modo, los planes nuevos ahora también usan Kaneo. Para regresar, ejecuta `agi install track --tracking solo`, que además quita las partes de Kaneo. Si agi nombra dos comandos para elegir, es que había otro modo guardado. Ejecuta el que quieras.

**`agi run plan progress` se detiene en el modo `kaneo`.** Lee el tablero él mismo, así que necesita la dirección y el proyecto en `.plans/settings.json`, y un token que guardas en Configuration, en la pestaña Kaneo.
