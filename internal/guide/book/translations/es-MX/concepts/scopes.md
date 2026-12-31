---
title: Alcances
summary: Instala para ti en esta computadora, o para un solo proyecto
source: 7fc7f316a99c
---

El [alcance](../start/glossary.md#scope) de un [elemento](../start/glossary.md#item) es dónde tiene efecto.

- **Tu usuario:** el elemento tiene efecto en todos los repositorios de esta computadora, solo para ti. Tus repositorios no cambian.
- **Un repositorio (proyecto):** tiene efecto solo ahí, para todos los que tengan el repositorio, porque se hace commit de los archivos junto con él.

## Cómo elegir {#how-to-choose}

Tus costumbres van en tu usuario. Una regla que acordó el equipo va en el proyecto. Si no sabes cuál, elige tu usuario, porque así no cambia ningún repositorio.

Un elemento puede estar en los dos lugares. Las dos copias son independientes: cada una se instala y se quita por separado.

Los elementos que trabajan juntos deben estar en el mismo alcance. Por ejemplo, `/planning` (en Codex, `$planning`) acepta un PRD, una especificación escrita, solo cuando `planning` y `prd` están instalados en el mismo.

## En un proyecto {#in-a-project}

Dale a agi la raíz del repositorio. Después haz commit de los archivos que escribe. Cada persona de tu equipo también necesita agi: sin él, Claude Code rechaza los pasos que revisa una [protección](../concepts/guards.md) del elemento.

Algunos elementos solo son para tu usuario, como `model-ladder` y `statusline`. Con `--project`, agi los rechaza. [Lo que agi cambia en tu computadora](../start/changes.md) trae la lista de esos elementos y de cada archivo que escribe agi.

## Comandos {#commands}

Para tu usuario:

```sh
agi install commit
agi uninstall commit
```

Para un repositorio, ejecuta estos en su raíz:

```sh
agi install commit --project .
agi uninstall commit --project .
```

Cada `uninstall` quita solo su propia copia. Para revisar antes de que algo cambie, agrega `--dry-run`.

Para ver dónde está instalado cada elemento, ejecuta `agi catalog`. Muestra una línea como esta por cada uno, que empieza con installed (instalado) y dice si está en tu usuario (user) o en un proyecto (project):

```output
installed: user (claude, codex); project /home/jane/bookings (claude, codex)
```
