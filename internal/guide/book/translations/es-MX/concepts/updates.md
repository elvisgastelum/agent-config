---
title: Actualizaciones
summary: Versiones nuevas, canales y cómo regresar a la anterior
source: 24669ef52b1d
---

Una actualización tiene dos mitades: el programa y los textos que instaló. Una versión nueva puede traer mejores skills y [protecciones](../start/glossary.md#guard), así que después de una actualización agi vuelve a escribir los [elementos](../start/glossary.md#item) instalados. Lo hace para tu usuario y en cada repositorio donde instalaste alguno.

## Obtén una versión nueva {#getting-a-new-version}

agi nunca busca una versión nueva por su cuenta ni muestra avisos. Tú preguntas.

```sh
agi self-update --dry-run
agi self-update
```

El primer comando te dice si hay una versión nueva y no cambia nada. El segundo la muestra, te pregunta, reemplaza el programa y vuelve a escribir los elementos. Después reinicia las sesiones abiertas.

Si vienes de v0.34.0 o anterior, [pasa primero por v0.35.0](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#update-through-v0350). Si te saltaste ese paso y las protecciones rechazan todo, ejecuta `agi install` y reinicia las sesiones abiertas.

Si instalaste con Homebrew o Scoop, actualiza con esa herramienta y después ejecuta `agi install`.

Con Homebrew:

```sh
brew upgrade --cask elvisgastelum/tap/agent-config
agi install
```

Con Scoop:

```sh
scoop update agent-config
agi install
```

## Lo que agi hace por su cuenta {#what-agi-does-by-itself}

Al inicio de la mayoría de los comandos, como `agi status`, agi revisa si el programa es más nuevo que los archivos instalados. Si lo es, los vuelve a escribir y te avisa:

```output
agent-config: re-applied the configuration for 0.36.0 after an upgrade: user scope
```

El mensaje dice que volvió a aplicar la configuración de tu usuario después de una actualización. Si habías cambiado un archivo completo, primero lo guarda en los respaldos. En un repositorio conectado a un [repo de planes](../concepts/plan-repo.md), agi también trae y sube los planes del equipo. Nada corre en segundo plano.

En un repositorio, los archivos nuevos aparecen como cambios en git. Espera a que las demás personas de tu equipo actualicen agi, y después haz commit de esos archivos.

## En equipo {#with-a-team}

Una versión anterior de agi se detiene ante un archivo de configuración o un plan que usa algo que no conoce. Así que actualiza todas las computadoras y tus comprobaciones automáticas (CI) antes de que el equipo empiece a usar algo nuevo. Un [repo de planes](../concepts/plan-repo.md) es un ejemplo: necesita v0.37.0 en todas partes.

Puedes anotar la versión más antigua que sirve, por ejemplo `"minAgiVersion": "0.37.0"` en `.plans/settings.json` de un repositorio. Entonces `agi doctor` avisa en una computadora que tenga una anterior. El archivo `plan-repo.json` de un repo de planes tiene la misma opción de configuración, y ahí una versión anterior de agi se niega a trabajar hasta que la actualices. No se pierde nada: los cambios pendientes en esa computadora se suben después de la actualización.

## Canales {#channels}

Un [canal](../start/glossary.md#channel) decide qué versiones recibes.

| Canal | Lo que recibes |
|---|---|
| `stable` | Versiones terminadas. Es el valor predeterminado. |
| `development` | Versiones de prueba de lo que viene, antes de que llegue a stable |
| `experimental` | Versiones de prueba para experimentar con cosas nuevas |

Los dos canales de prueba pueden tener elementos que stable todavía no tiene.

Para cambiar de canal, ejecuta `agi self-update --channel development`. Las actualizaciones siguientes usan ese canal. `agi self-update --stable` te regresa a stable. Si tu versión es más nueva que la estable más reciente, la conservas hasta que salga una estable más nueva.

Homebrew y Scoop solo tienen stable.

## Regresar {#going-back}

Cada actualización guarda primero un punto de restauración: el programa, tu configuración y los elementos. Para regresar no necesitas descargar nada. También deshace los cambios de configuración que hayas hecho desde entonces.

```sh
agi self-update --restore --dry-run
agi self-update --restore
```

El primer comando solo muestra lo que pasaría. Hay un solo punto de restauración, así que restaurar una segunda vez trae de regreso la versión más nueva. Esto no funciona con Homebrew ni con Scoop.
