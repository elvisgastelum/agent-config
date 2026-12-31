---
title: Inicio rápido
summary: Instala agi, prueba un elemento y después quítalo
source: 05bf85d1da5c
---

Aquí instalas agi, agregas un [elemento](../start/glossary.md#item), lo ves funcionar y lo vuelves a quitar. Necesitas git y uno de los cuatro agentes: Claude Code, Codex, OpenCode o Pi.

El elemento es `commit`. No necesita cuenta y funciona con los cuatro. Con él, tu agente escribe commits con una línea de título y nada más.

## Instala agi {#install-agi}

En Linux y macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

En Windows, en PowerShell:

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1)))
```

El programa queda en `~/.local/bin`. Si esa carpeta no está en tu PATH, el instalador muestra la línea que tienes que agregar; en Windows agrega la carpeta él mismo.

Después ejecuta `agi doctor`, que busca tus agentes. Salida abreviada:

```output
ok   claude             cli on PATH, ~/.claude
warn codex              not installed
```

Un `warn` de un agente que no usas no es problema.

## Primero mira {#look-first}

`agi install commit --dry-run` muestra lo que escribiría y no cambia nada. Salida abreviada:

```output
Claude Code
  create    commit skill commit ~/.claude/skills/commit/SKILL.md
  create    commit instructions block ~/.claude/CLAUDE.md
  create    PreToolUse hook (Bash) commit guard ~/.claude/settings.json
  ...
  create    guide skill agi ~/.claude/skills/agi/SKILL.md
  create    guide instructions block ~/.claude/CLAUDE.md

10 change(s) (dry run).
```

Las dos últimas líneas son el elemento `guide`: una [skill](../start/glossary.md#skill) llamada `agi` y un [bloque](../start/glossary.md#instructions-block) corto en el archivo de instrucciones de tu agente. Le dicen a tu agente qué comandos de agi existen. Los dos se agregan solos cuando instalas algo para tu usuario.

## Instala el elemento {#install-the-item}

Ejecuta `agi install commit`. Muestra la misma lista y te pide confirmación. Escribe `y`.

```output
Apply 10 change(s)? (y/N) y
...
Applied 10 change(s). Restart running agent sessions to load them.
```

La última línea te pide reiniciar las sesiones de tu agente que estén abiertas, para que carguen los cambios.

## Velo funcionar {#see-it-work}

Inicia una sesión nueva de tu agente en un repositorio que tenga un cambio pendiente de commit. Pídele "Haz commit de este cambio." Después ejecuta `git log -1`. El mensaje es una sola línea de título, sin líneas que mencionen al agente.

En Claude Code también hay una [protección](../start/glossary.md#guard). Cuando el agente intenta hacer un commit con un segundo párrafo, la protección lo rechaza:

```output
commit-guard: multiple -m flags create a commit body.
Use a single title line: git commit -m "type(scope): summary" (see the commit skill).
```

La protección explica que, con más de un mensaje, el commit lleva un cuerpo, y pide una sola línea de título.

Los demás agentes solo tienen la regla como texto.

`agi status` muestra cada cosa que agi escribió. `ok` significa que está tal como se instaló. Salida abreviada:

```output
ok       claude    commit skill commit  ~/.claude/skills/commit/SKILL.md
ok       claude    commit instructions block  ~/.claude/CLAUDE.md
```

## El menú {#the-menu}

No tienes que saberte los comandos. Ejecuta `agi` solo en una terminal y se abre un menú. Muévete con las flechas, abre con Enter y regresa con Esc.

| Opción | Lo que haces ahí |
|---|---|
| Catalog | Instalar y quitar elementos |
| Status y Doctor | Ver qué está instalado y qué falta |
| Configuration | Elegir dónde se le da [seguimiento](../items/track.md) al avance y qué versiones recibes |
| Update y Uninstall | Obtener una versión nueva o quitar todo |

## Quítalo {#take-it-back-out}

Ejecuta `agi uninstall commit` y escribe `y`. Salida abreviada:

```output
Undo 7 change(s)? (y/N) y
removed       commit instructions block  ~/.claude/CLAUDE.md
removed       commit skill commit  ~/.claude/skills/commit/SKILL.md
...
note guide stays installed. To remove it too, run `agi uninstall guide`.
```

La nota del final dice que la guía sigue instalada. Ejecuta entonces `agi uninstall guide`. agi lo recuerda y no vuelve a agregar la guía por su cuenta; `agi install guide` la trae de regreso.

`agi status` ahora muestra `Nothing installed.`, es decir, que no hay nada instalado. Tu agente está como antes.

Para quitar agi en Linux o macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh -s -- --uninstall
```

En Windows, vuelve a ejecutar la línea de instalación con ` -Uninstall` al final.

Quedan dos carpetas, con la configuración de agi y los respaldos de los archivos que reemplazó. Bórralas solo cuando `agi status` haya dicho que no hay nada instalado. Así agi también olvida que quitaste la guía:

```sh
rm -r ~/.config/agent-config ~/.local/state/agent-config
```

Si agregaste la línea del PATH, quítala también. [Lo que agi cambia en tu computadora](../start/changes.md) tiene la lista completa.

## Sigue {#next}

Ve a [Elige un flujo de trabajo](../start/choose.md) o a [De cero a experto](../start/zero-to-hero.md).

Si te quedaste con agi, también tienes toda esta guía: `agi guide --serve` la abre en tu navegador, incluso sin internet.
