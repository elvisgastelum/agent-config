---
title: Títulos de commits
summary: Recibe un título de commit de una línea sin ningún crédito a la IA
source: aa32155ba937
---

## Qué cambia para ti {#what-changes-for-you}

Cada commit que hace tu agente tiene una sola línea de título. No lleva texto abajo, ni líneas `Co-Authored-By` o "Generated with". Los textos de los pull requests tampoco llevan esas líneas.

Un pequeño [agente](../start/glossary.md#agent) auxiliar llamado `commit-writer` escribe el título. Ese agente lee el cambio, así que tu [sesión](../start/glossary.md#session) no tiene que hacerlo. Usa un modelo barato o, en Codex, el modelo de tu sesión con poco razonamiento.

El título sigue el estilo de tus últimos commits. Si no hay ninguno que seguir, se ve así: `fix(export): mostrar el último día`.

Los commits que escribes tú en tu propia terminal no cambian. Esta es una regla para el agente, no para git.

## Un ejemplo {#an-example}

A tu app le agregas la exportación de reservaciones. En cada paso le dices a tu agente "Haz commit de este cambio". Después, `git log -3 --oneline` muestra algo así:

```output
4f1c2ab feat(export): omitir las reservaciones canceladas
91d07e3 feat(export): agregar el botón de exportar
c02b8d5 fix(bookings): mostrar el último día
```

En Claude Code, una [protección](../start/glossary.md#guard) rechaza un commit que lleva más que el título. La protección explica que, con más de un mensaje, el commit lleva un cuerpo, y pide una sola línea de título:

```output
commit-guard: multiple -m flags create a commit body.
Use a single title line: git commit -m "type(scope): summary" (see the commit skill).
```

No tienes que hacer nada. El agente lo intenta otra vez con una sola línea.

## Opciones de configuración {#settings}

No hay nada que configurar. En Claude Code, el elemento además vacía la opción de configuración que agrega la línea de crédito. Al quitar el elemento, regresa tu valor anterior.

## Funciona bien con {#works-well-with}

[Continue](../items/continue.md) y [Brief](../items/brief.md) hacen muchos commits, y usan este elemento en cada uno. Pon la razón de un cambio en el pull request, que es donde la busca quien revisa.

Para darle la regla a todo tu equipo, instala el elemento en el repositorio y haz commit de los archivos. [Alcances](../concepts/scopes.md) explica cómo.

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**Un commit todavía tiene texto debajo del título.** Codex, OpenCode y Pi no tienen protección, solo la regla como texto. Di "Deja este commit en una sola línea de título" antes de subirlo. Los commits anteriores a la instalación se quedan como están.

**Tu equipo quiere un texto en cada commit.** Entonces este elemento no es para ti. No hay opción para eso.
