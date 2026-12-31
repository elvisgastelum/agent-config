---
title: Reparar los permisos de Claude Code en una Mac
summary: Desbloquea Claude Code cuando macOS no lo deja arrancar, en esta Mac o por ssh
source: c436762c0768
---

## Qué cambia para ti {#what-changes-for-you}

A veces `claude` se queda congelado o nunca arranca en una Mac, porque macOS detiene el programa. La parte de macOS que revisa los programas se atoró, o está preguntando algo en una pantalla que nadie ve. Este elemento averigua qué pasa y lo repara.

Lo puedes hacer de dos formas:

- Ejecuta `agi run fix-claude-code` en una terminal. Eliges la Mac y después diagnosticar o reparar.
- Pídeselo a un [agente](../start/glossary.md#runtime) que todavía funcione, como Codex. La [skill](../start/glossary.md#skill) de este elemento le dice qué hacer.

Diagnosticar no cambia nada. Reparar le quita a este programa, y a ningún otro, la marca que macOS pone a las descargas. Solo si sigue congelado, también reinicia la parte de macOS que revisa los programas, y para eso necesita la contraseña de administrador. Nunca reinicia la Mac, y rechaza un programa que no esté firmado por Anthropic.

Escribes la contraseña sin que se vea. No se guarda, y nunca debe ir en el chat.

## Un ejemplo {#an-example}

En la Mac donde construyes la app de reservaciones, `claude` no muestra nada. Ejecutas `agi run fix-claude-code diagnose`. La salida, abreviada, dice que la firma es de Anthropic, que el archivo tiene la marca de cuarentena y que el programa se quedó congelado al arrancar:

```output
signature
  ok   signed by Anthropic PBC (Team Q6L2SF6YDW)
quarantine
  ..   com.apple.quarantine is set
launch
  FAIL launch hung for 20s and was killed
  ..   run again with 'fix' to repair
```

El programa es auténtico, pero tiene la marca de descarga. Ejecutas `agi run fix-claude-code fix`, que termina así, ya sin la marca y arrancando:

```output
fix
  ok   removed quarantine flag
  ok   launches: 2.1.340 (Claude Code)
```

## Opciones de configuración {#settings}

Estas opciones del comando son las que importan:

- `--binary <path>`, cuando tienes más de un `claude` y se revisa el que no es.
- `--timeout <seconds>`, cuando una Mac lenta necesita más de 20 segundos para arrancarlo.

Para otra Mac, usa `agi run fix-claude-code remote <host> diagnose`, también desde Linux. Esa Mac necesita agi, este elemento y un acceso por ssh con llave.

## Funciona bien con {#works-well-with}

Un segundo agente, porque Claude Code no puede ayudar mientras no arranca. En [T3 Code](../items/t3-code-integration.md), el agente pide la contraseña en una tarjeta privada.

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**"sudo failed".** `agi run fix-claude-code fix` no pide contraseña. Ejecuta solo `agi run fix-claude-code` y escríbela ahí.

**Sigue congelado después de reparar.** En la Mac, abre Configuración del Sistema > Privacidad y seguridad y elige Abrir de todos modos, o reiníciala. Antes de reiniciar una Mac que está lejos, asegúrate de que ssh va a funcionar después: con FileVault, primero espera una contraseña en su propia pantalla.

**Claude Code arranca, pero pregunta demasiado.** Ese es otro asunto: consulta [Omitir siempre los permisos](../items/bypass-permissions.md).
