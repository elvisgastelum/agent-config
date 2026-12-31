---
title: Continue
summary: Construye el siguiente ticket, o varios a la vez, hasta el pull request
source: c089149f88dd
---

## Qué cambia para ti {#what-changes-for-you}

Tienes `/continue` (en Codex, `$continue`), y este sí construye. Para un ticket crea una rama, escribe el cambio con pruebas, pide que lo revisen, ejecuta las comprobaciones de tu proyecto, hace commit, sube la rama y abre un pull request.

| Tú escribes | Construye | Quién fusiona |
|---|---|---|
| `/continue` | El siguiente ticket | Tú |
| `/continue <ID>` | Ese ticket | Tú |
| `/continue parallel 3` | Hasta 3 tickets a la vez (4 si no das un número) | El agente |
| `/continue parallel-wave` | Todos los tickets de una [épica](../start/glossary.md#epic) que ya pueden empezar | El agente |

En los dos últimos, cada ticket tiene su propio [worktree](../start/glossary.md#worktree), una copia de trabajo aparte. El agente fusiona los pull requests uno por uno, cada uno cuando pasan sus comprobaciones. Usa estos dos solo si estás de acuerdo con eso. Cuando solo puede empezar un ticket, los dos funcionan como `/continue`, y fusionas tú.

## Un ejemplo {#an-example}

La planeación de la exportación de reservaciones dejó dos tickets: el botón y el archivo. En una sesión nueva escribes:

```text
/continue
```

Te muestra los tickets abiertos del [plan](../start/glossary.md#plan), y eliges el botón. Con un tablero de Kaneo, toma sin preguntar el primer ticket que no esté bloqueado. En un [repo de planes](../concepts/plan-repo.md), primero lee lo que cambió tu equipo y [aparta](../start/glossary.md#claim) el ticket, para que nadie más lo empiece.

Te informa el ticket, la rama, el enlace del pull request y las comprobaciones. Tú revisas y fusionas.

Al día siguiente escribes `/continue` otra vez. Ve que ya se fusionó, marca ese ticket como terminado y te ofrece el archivo.

## Opciones de configuración {#settings}

No hay nada que configurar. Pon las reglas, como la forma de ejecutar tus pruebas, en el archivo de instrucciones de tu repositorio (`CLAUDE.md` o `AGENTS.md`).

## Funciona bien con {#works-well-with}

[Planeación](../items/planning.md) escribe los tickets. [Escalera de modelos](../items/model-ladder.md) trae los agentes que leen, editan y revisan. [Commit](../items/commit.md) escribe los títulos de los commits. Para toda una épica, usa [Brief](../items/brief.md). Consulta [Construye en olas paralelas](../workflows/parallel-waves.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**No encuentra ningún ticket.** `agi run plan progress` muestra lo que tiene un plan. No cuenta el plan de un `/planning` sin terminar, ni tampoco el ticket de otro repositorio. En un tablero de Kaneo, puede que todos los tickets abiertos estén esperando a otro.

**Se le pasa una decisión.** Lee el ticket, no todo el plan. Agrega la decisión a la lista de lo que debe cumplirse cuando el ticket esté terminado.

**Un ticket sigue "in progress" (en curso) después de fusionar.** Con un plan, el siguiente `/continue` lo marca como terminado. Le pregunta a GitHub con el programa `gh`, o muestra el comando cuando no lo tienes. En un tablero de Kaneo, mueve el ticket tú.

**Una ejecución en paralelo deja de fusionar.** Puede que un pull request necesite la revisión de una persona. Se queda abierto, y el informe dice qué falta.
