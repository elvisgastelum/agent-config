---
title: Omitir siempre los permisos
summary: Inicia cada sesión de Claude Code con bypass activado, para que use las herramientas sin preguntar
source: 9f6403c9ead2
---

## El riesgo {#the-risk}

Claude Code deja de preguntar antes de la mayoría de los pasos. Ejecuta comandos, borra archivos y usa la red de inmediato. Un error ocurre antes de que puedas decir que no.

Una página web, un issue o un archivo pueden traer texto escrito para engañar al agente. Esto se llama inyección de prompts. Nadie revisa el paso que sigue.

Los creadores de Claude Code dicen que uses este modo [solo en un contenedor o una máquina virtual sin acceso a internet](https://code.claude.com/docs/en/permission-modes). Normalmente, Claude Code te advierte la primera vez. Este elemento apaga esa advertencia, así que toma esta página como la advertencia.

El elemento tiene efecto en cada [sesión](../start/glossary.md#session) nueva en una terminal, también en un repositorio que no conoces, a menos que ese repositorio o tu organización definan otro modo. Con el elemento instalado, hasta el modo plan puede cambiar archivos sin preguntar.

Si solo quieres menos preguntas, mira primero el modo `auto`. Ahí, un segundo modelo revisa los pasos en tu lugar.

## Qué cambia para ti {#what-changes-for-you}

Inicias `claude` como siempre. No te pregunta antes de ejecutar tus pruebas, así que el trabajo largo sigue sin ti. La línea de abajo muestra `bypass permissions on`, es decir, que el bypass está activado.

Algunas cosas se siguen cumpliendo:

- tus propias reglas `deny` y `ask` en la configuración de Claude Code
- las [protecciones](../start/glossary.md#guard) de agi
- una pregunta antes de borrar tu carpeta personal, cuando Claude Code reconoce el comando

Si lo desinstalas, regresa el modo que tenías. Eso no deshace lo que hizo una sesión.

## Un ejemplo {#an-example}

Claude Code, agi y este elemento están instalados en un contenedor, con una copia de tu app de reservaciones. Ahí escribes "Agrega el botón de exportar y ejecuta las pruebas hasta que pasen", y te vas. Más tarde lees el cambio con `git diff`.

Para el repositorio de un desconocido, inicia una sesión que sí pregunte:

```sh
claude --permission-mode default
```

## Opciones de configuración {#settings}

No hay nada que configurar en agi. En Claude Code, escribe una regla `deny` para lo que no debe pasar, como `Bash(git push *)`. No es un muro: el mismo comando escrito de otra forma puede pasar.

## Funciona bien con {#works-well-with}

Un contenedor para el propio Claude Code, y el trabajo guardado en commits, para que puedas regresar. Las protecciones de [Commit](../items/commit.md) y [Planeación](../items/planning.md) siguen funcionando.

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**Todavía pregunta.** La sesión estaba abierta antes de la instalación, o el repositorio o tu organización definen otro modo. La extensión de VS Code necesita que actives el bypass aparte.

**No arranca como root.** En Linux y macOS, Claude Code no permite este modo para root ni con `sudo`.
