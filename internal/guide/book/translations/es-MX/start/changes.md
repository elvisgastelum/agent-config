---
title: Lo que agi cambia en tu computadora
summary: Cada tipo de archivo que escribe agi y cómo deshacer cada uno
source: d0043776bb80
---

agi escribe archivos en tres lugares: la carpeta de configuración de tu agente de código, un repositorio cuando se lo pides y sus propias carpetas. No corre en segundo plano: lo arrancas tú o lo arranca tu agente, por ejemplo para una [protección](../start/glossary.md#guard).

![agi escribe en las carpetas de tu usuario, en un repositorio cuando se lo pides y en sus propias carpetas](changes.svg)

## Para tu usuario {#for-your-user}

`agi install <item>` escribe aquí:

| Qué | Claude Code | Codex | OpenCode | Pi |
|---|---|---|---|---|
| Carpeta | `~/.claude` | `~/.codex` | `~/.config/opencode` | `~/.pi/agent` |
| Reglas (un bloque en este archivo) | `CLAUDE.md` | `AGENTS.md` | `AGENTS.md` | `AGENTS.md` |
| Skills | `skills/` | `skills/` | `skills/` | `skills/` |
| Acciones como `/planning` | `skills/` | `skills/` | `commands/` | `prompts/` |
| Agentes auxiliares | `agents/` | `agents/` | `agents/` | `agents/` |
| Protecciones y configuración | `settings.json` | nada | nada | nada |
| Servidor MCP | `~/.claude.json` | `config.toml` | `opencode.json` | `mcp.json` |

`settings.json` también guarda la línea de estado (`statusline`), el modo de permisos (`bypass-permissions`) y, con `track` para un [repo de planes](../concepts/plan-repo.md), los hooks que muestran lo que cambió tu equipo. Un [servidor MCP](../start/glossary.md#mcp-server) llega con `mcp-server`, con `track` para un repo de planes y cuando configuras Kaneo. Cuando tienes los agentes de revisión de [Gentle AI](../start/glossary.md#gentle-ai), `model-ladder` también configura sus modelos: en `agents/`, en `opencode.json` y, para Pi, además en `subagents.json` y `~/.pi/gentle-ai/models.json`.

agi respeta `CLAUDE_CONFIG_DIR`, `CODEX_HOME` y otras variables parecidas.

## Para un repositorio {#for-one-repository}

`agi install <item> --project <folder>` escribe en esa carpeta:

| Qué | Claude Code | Codex | OpenCode | Pi |
|---|---|---|---|---|
| Reglas | `CLAUDE.md` | `AGENTS.md` | `AGENTS.md` | `AGENTS.md` |
| Skills | `.claude/skills/` | `.agents/skills/` | `.opencode/skills/` | `.pi/skills/` |
| Acciones | `.claude/skills/` | `.agents/skills/` | `.opencode/commands/` | `.pi/prompts/` |
| Agentes auxiliares | `.claude/agents/` | `.codex/agents/` | `.opencode/agents/` | `.pi/agents/` |
| Protecciones y configuración | `.claude/settings.json` | nada | nada | nada |
| Servidor MCP | `.mcp.json` | `.codex/config.toml` | `opencode.json` | `.pi/mcp.json` |

Haz commit de estos archivos para compartir el elemento; cada persona de tu equipo también necesita agi. `track` además define un valor en `.plans/settings.json`. Los planes de `.plans` salen de `/planning`.

`guide`, `model-ladder`, `statusline`, `bypass-permissions` y `fix-claude-code-permissions` solo se instalan para tu usuario.

## Carpetas de agi {#folders-of-agi}

- `~/.config/agent-config`: tus elecciones y opciones de configuración, y tu token de Kaneo si guardaste uno.
- `~/.local/state/agent-config`: la lista de todo lo que escribió agi (`manifest.json`), `backups/`, los briefs de `/brief` y, después de actualizar agi, la versión anterior.
- `~/.local/share/agent-config`: el pequeño lanzador que usan las protecciones y la línea de estado, la copia del repo de planes de tu equipo, lo que cada sesión ya vio de la [bandeja de entrada](../start/glossary.md#inbox) y, cuando compilaste agi desde una rama, su código fuente.
- `~/.local/bin`: el programa `agi`, sus nombres anteriores `agent-config` y `model-ladder`, y un archivo pequeño sobre la instalación.

En Windows también están bajo tu carpeta de usuario.

## Lo que envía agi {#what-agi-sends}

agi envía planes a otras personas solo en dos casos: cuando alguien ejecuta `agi run plan publish`, y en un repositorio que conectaste a un [repo de planes](../concepts/plan-repo.md). Ahí, la mayoría de los comandos de agi suben los planes, PRD y páginas de sprints que hayas cambiado. Con ellos van tu nombre y correo de git, tu nombre corto, el nombre del repositorio de código y el id de la [sesión](../start/glossary.md#session) del agente.

`publish` sube tu rama, así que también se van los commits de esa rama que todavía no habías subido. agi nunca hace commit de tu código por sí solo.

## Archivos que ya tenías {#files-you-had-before}

**Archivos compartidos**, como `CLAUDE.md` o `settings.json`: agi cambia solo su parte. Una opción que haya reemplazado regresa al desinstalar. Su parte de `CLAUDE.md` o `AGENTS.md` está entre dos líneas que la marcan. No escribas nada entre ellas: agi lo sobrescribe o lo borra sin guardar copia, y `agi status` no lo muestra.

**Archivos completos** en una ruta que agi necesita, como tu propia skill `commit`: agi primero copia la tuya a `~/.local/state/agent-config/backups/<time>/<old path>`. Al desinstalar, la vuelve a poner en su lugar.

Si después editas un archivo así, la siguiente instalación o actualización guarda tu copia en `backups` y vuelve a escribir el texto de agi.

## Revisa, simula, deshaz {#look-preview-undo}

| Quieres | Comando |
|---|---|
| Ver qué está instalado y si cambió | `agi status` |
| Ver qué cambiaría | `agi install <item> --dry-run` o `agi uninstall <item> --dry-run` |
| Quitar un elemento de tu usuario | `agi uninstall <item>` |
| Quitarlo de un repositorio | `agi uninstall <item> --project <folder>` |
| Quitar todo, incluidos los repositorios | `agi uninstall` |

En el estado, `ok` es que sigue como se instaló, `drifted` es que cambió desde entonces y `missing` es que ya no está.

## Lo que se queda {#what-stays}

Después de desinstalar, esto se queda:

- los archivos completos de agi y las opciones que editaste; agi te dice cuáles son, y `--force` también los quita
- tus planes en `.plans`
- las carpetas de agi, con los respaldos, y el programa mismo; [Quítalo](../start/quick-start.md#take-it-back-out) explica cómo borrarlos
- `~/.local/share/agent-config`, si todavía está. Si usas un repo de planes, revisa antes: los cambios que no se han subido están únicamente en su carpeta `plan-repos`. Antes de quitar agi, ejecuta `agi status` en un repositorio conectado de cada repo de planes que uses, y comprueba que ninguna línea empiece con `warning:`. Después ya puedes borrar la carpeta.
