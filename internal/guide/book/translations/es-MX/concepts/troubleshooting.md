---
title: Solución de problemas
summary: Qué revisar cuando agi o un elemento no funciona
source: e170774371c5
---

Empieza con dos comandos. `agi doctor` revisa tus agentes y lo que agi necesita. `agi status` muestra cada archivo instalado y si cambió. Los dos son para revisar y no reparan nada. Solo el primer comando después de actualizar agi puede, además, volver a escribir los elementos instalados: consulta [Actualizaciones](../concepts/updates.md).

Después busca abajo lo que estás viendo.

## agi: command not found {#agi-command-not-found}

Tu terminal no encuentra el comando. El script de instalación pone el programa en `~/.local/bin`, y la terminal no busca ahí. Agrega la carpeta a tu PATH con la línea de abajo; después cierra tu sesión en la computadora y vuelve a entrar. En zsh, el predeterminado en macOS, escribe en `~/.zprofile` en lugar de `~/.profile`. En Windows el instalador agrega la carpeta, así que basta con abrir una terminal nueva.

```sh
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.profile
```

Si `~/.local/bin/agi` no existe, instala agi otra vez con [Inicio rápido](../start/quick-start.md).

## Claude Code rechaza pasos con agi: not found {#claude-code-refuses-steps-with-agi-not-found}

Una [protección](../start/glossary.md#guard) no encuentra agi, así que rechaza el paso por seguridad. Corrige el PATH como arriba o instala agi otra vez. Después reinicia la sesión.

## Se rechaza un paso {#a-step-is-refused}

Es una protección que hace su trabajo. Consulta [Protecciones](../concepts/guards.md).

## Falta una skill o una acción {#a-skill-or-an-action-is-missing}

1. Reinicia la sesión. Una que está abierta se queda con lo que tenía al empezar.
2. Ejecuta `agi catalog`. Muestra para qué agentes y dónde está instalado el elemento. En un proyecto, solo tiene efecto ahí.
3. En Codex, escribe `$planning`, no `/planning`.
4. Si agregaste otro agente después de instalar, agi se queda con los agentes que guardó. Indica todos los que quieras, porque un agente que dejes fuera pierde el elemento.

```sh
agi install commit --runtime claude --runtime opencode
```

## agi dice que un comando necesita un elemento {#agi-says-that-a-command-needs-an-item}

Por ejemplo, `agi run sprint next` necesita el elemento `sprint`. El mensaje indica el comando para instalarlo. Algunos nombres anteriores pasaron a estar bajo `run`: `query` ahora es `agi run query`. El mensaje dice el nombre nuevo.

## agi dice que el repositorio no está conectado a un repo de planes {#agi-says-that-the-repository-is-not-connected-to-a-plan-repo}

`agi run sprint`, `agi run claim`, `agi run inbox` y los PRD nuevos solo funcionan con un [repo de planes](../concepts/plan-repo.md). [Configura uno](../concepts/plan-repo.md#set-it-up), o conéctate al de tu equipo. Si tu equipo ya tiene uno, puede que estés en una rama sin su archivo de configuración: actualiza la rama.

## agi dice unknown field o unknown value {#agi-says-unknown-field-or-unknown-value}

Un archivo de configuración se escribió para un agi más nuevo: tiene un campo o un valor que el tuyo no conoce. Actualiza agi en esta computadora. Consulta [Actualizaciones](../concepts/updates.md#with-a-team).

## Una línea empieza con warning {#a-line-starts-with-warning}

Es un aviso, y tu comando sí se ejecutó. La línea dice qué dejó fuera agi o qué no pudo compartir, y casi siempre qué hacer. Para un repo de planes, consulta [Cuando agi te avisa](../concepts/plan-repo.md#when-agi-warns-you), y para los planes de tu repositorio, consulta [Planes](../concepts/plans.md#when-agi-warns-about-a-plan).

## El estado muestra drifted o missing {#the-status-shows-drifted-or-missing}

`drifted` significa que alguien cambió el archivo después de la instalación, y `missing` significa que ya no está. `agi install --dry-run` muestra lo que se volvería a poner, y `agi install` lo hace.

Si es un archivo completo que cambió, primero se guarda en `~/.local/state/agent-config/backups`, y agi muestra dónde. En `CLAUDE.md` o `AGENTS.md`, escribe tus reglas fuera de las dos líneas que marcan la parte de agi.

## Un problema después de actualizar {#a-problem-after-an-update}

Reinicia las sesiones abiertas y ejecuta `agi install`. Si el problema sigue, `agi self-update --restore` regresa a la versión anterior. Consulta [Actualizaciones](../concepts/updates.md).

## Al desinstalar se quedó un archivo {#an-uninstall-kept-a-file}

Cambiaste el archivo, así que agi lo dejó y lo muestra como `kept-modified`. Consérvalo, o vuelve a desinstalar con `--force`.

## Sigues sin resolverlo {#still-stuck}

Abre un issue en [la página de issues](https://github.com/elvisgastelum/agent-config/issues) con la salida de `agi doctor` y `agi --version`. Lee antes la salida, porque puede mostrar nombres de carpetas.
