---
title: Repo de planes
summary: Un solo repositorio de git para los planes, las especificaciones y los sprints de todo un equipo
source: b7026a11dee6
---

Un [plan](../start/glossary.md#plan) en `.plans` pertenece a un repositorio de código. Cuando un equipo tiene varios, un ticket de uno muchas veces espera a un ticket de otro, y nadie lo ve. Un repo de planes resuelve esto: un solo repositorio de git que guarda los planes, los [PRD](../start/glossary.md#prd) y las páginas de sprints de todos ellos.

No hay que mantener ningún servidor. agi guarda una copia del repo de planes en cada computadora, trae lo nuevo y sube lo que cambiaste. Nadie escribe un comando de git para eso.

![Dos personas trabajan en repositorios de código distintos, y agi mantiene iguales sus copias del repo de planes](plan-repo.svg)

## Cuándo usarlo {#when-to-use-one}

Úsalo cuando un equipo tiene varios repositorios de código, o cuando quieres `/prd` y `/sprint`, que solo escriben ahí. Para un solo repositorio, el modo `shared` de [Seguimiento](../items/track.md) es más simple. Si trabajas por tu cuenta, no necesitas ninguno de los dos.

## Antes de empezar {#before-you-start}

- Todas las computadoras, y tus comprobaciones automáticas (CI), necesitan agi v0.37.0 o más nuevo. Las versiones anteriores se detienen en el archivo de configuración que nombra un repo de planes.
- Necesitas git 2.34 o más nuevo, y una dirección `https` o `ssh` a la que git llegue sin pedir contraseña.
- Cada persona necesita un nombre corto, que agi escribe junto a sus cambios. Si tu `user.name` de git es un nombre completo con espacios, pon un nombre corto que vaya con él. Para Ana Lopez es `git config --global agi.actor ana-lopez`, o la parte de su correo de git antes de la `@`. Si tu nombre tiene letras como `é`, usa esa parte del correo. Con cualquier otro nombre, tu equipo ve `AUTHOR MISMATCH` junto a tus decisiones.
- Quien puede leer el repo de planes lo lee todo. Quien puede subir cambios a él puede cambiar cualquier plan que tenga.

## Configúralo {#set-it-up}

| Quién | Qué hace |
|---|---|
| Todos, en cada computadora | Ejecuta `agi install track --tracking plan-repo` |
| Una persona, una vez | Crea un repositorio vacío en el servidor de git, sin README, y lo convierte en el repo de planes |
| La misma persona | Prohíbe los force push y el borrado de su rama principal, pero deja que el equipo suba a ella |
| Una persona, en cada repositorio de código | Lo conecta, después hace commit de `.plans/settings.json` y lo fusiona en la rama predeterminada |
| Todos los demás, en cada computadora | Hace pull de un repositorio de código y ejecuta `agi run plan repo connect` en él, una vez, en una terminal propia. Mientras no lo haga, los comandos de planes de agi se detienen ahí |

Estos son los dos comandos de la primera persona. El segundo se ejecuta en la carpeta del repositorio de código. `web` es el id de un [producto](../start/glossary.md#product):

```sh
agi run plan repo create git@github.com:team/plans.git --product web
agi run plan repo connect git@github.com:team/plans.git --product web
```

Ejecútalos en una terminal tuya. La primera vez, agi te pregunta si confías en la dirección, y nunca se lo pregunta a un agente. [Set up the plan branch](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#set-up-the-plan-branch) (en inglés) muestra cómo proteger la rama en GitHub, GitLab y Gitea.

## Trae lo que tienes {#bring-what-you-have}

```sh
agi run plan move --dry-run
agi run plan move
```

Esto copia los planes en `.plans` de la rama en la que estás, así que primero ve a la rama predeterminada y haz pull. Que lo haga una sola persona en cada repositorio. agi deja los archivos anteriores como están y no sobrescribe nada en el repo de planes.

A partir de entonces agi usa la copia del repo de planes, y avisa mientras `.plans` tenga el mismo plan. Cuando todo el equipo esté conectado, borra su carpeta de `.plans` y haz commit de eso.

Los PRD y las páginas de sprints de un agi anterior están en carpetas propias. `agi run plan move --pages` los copia, de todos los productos que agi conocía en tu computadora, también de uno de otro equipo. Así que primero lee su `--dry-run`. Con `--product <id>` copia solo los PRD de ese producto, y ninguna página de sprint.

## Un día de trabajo con él {#a-day-with-it}

Trabajas con los mismos comandos y acciones de antes. Esto es lo nuevo:

- **Apartas un ticket antes de empezarlo.** `/continue` lo hace por ti, o ejecutas `agi run claim <ticket>`. Gana el primer [apartado](../start/glossary.md#claim) que llega al repo de planes.
- **Tu agente lee la [bandeja de entrada](../start/glossary.md#inbox).** Muestra lo que cambió tu equipo: bloqueos, decisiones y apartados que perdiste. En Claude Code llega sola.
- **Un ticket puede nombrar su repositorio de código.** Entonces `/continue` lo ofrece solo ahí.
- **Una decisión nunca cambia.** Una nueva la reemplaza, y las dos se pueden seguir leyendo.

Para ver quién tiene cada ticket, ejecuta `agi run claim`. Salida abreviada:

```output
ticket          state    who  plan                     title
--------------  -------  ---  -----------------------  ------------------------
1mb4kck6362vsz  claimed  ana  12-2026/bookings-export  Botón de exportar
1mb4kck6yc2304  claimed  ben  12-2026/bookings-export  Archivo de reservaciones
```

`pending` en la segunda columna significa que el apartado no ha llegado al repo de planes y todavía no cuenta. `stale` significa que no ha llegado nada de quien lo apartó en 24 horas. Primero pregúntale. Después, `agi run claim <ticket> --take-over` hace tuyo el ticket, y `--release` suelta un apartado tuyo.

## Cuándo viajan los cambios {#when-things-travel}

La mayoría de los comandos de agi en un repositorio conectado primero traen lo nuevo y después suben lo que cambió. Entre un comando y otro no corre nada. Así que un cambio le llega a tu equipo con el siguiente comando de agi que ejecute cada persona o su agente.

Sin internet sigues como siempre. agi dice que no pudo llegar al repo de planes, guarda tus cambios y los envía después.

En Claude Code, una sesión de `/planning` no sube nada. Lo hace el siguiente comando de agi después de ella.

## Cuando agi te avisa {#when-agi-warns-you}

Una línea que empieza con `warning:` te dice qué no se compartió y por qué. Tu comando sí se ejecutó.

| Lo que dice | Lo que haces |
|---|---|
| No pudo llegar al repo de planes | Nada. Un comando posterior envía tus cambios. |
| Un archivo cambió en esta computadora y en el repo de planes | Dos personas cambiaron las mismas líneas de un texto, o el mismo PRD o página de sprint. Abre el archivo que nombra, deja el texto correcto y borra las tres líneas de marca. |
| Un archivo tiene algo que parece un secreto | Saca el valor del archivo. Mientras no lo hagas, agi no comparte nada tuyo ni recibe nada. |
| Un archivo no es de los que agi comparte, o es una página nueva que nadie ha agregado a git | Lo creaste a mano. Sácalo de la carpeta, ejecuta `agi run prd new` o `agi run sprint new`, y pon tu texto en el archivo nuevo. No necesitas git para esto, tampoco cuando la línea nombra un comando de git. |
| Un plan está en los dos lugares | agi usa el del repo de planes. Consulta [Trae lo que tienes](#bring-what-you-have). |

Cuando un comando mismo tiene algo que parece una contraseña o una llave, agi lo rechaza y no escribe nada. Si no es un secreto, pon el texto en un archivo y ejecuta `agi run plan repo allow-secret <file>` en tu propia terminal. Un agente no puede permitirlo. agi solo conoce las formas de las llaves comunes, así que nunca escribas una contraseña en un plan.

Si se subió un secreto real, primero anúlalo donde se emitió. Después sigue [estos pasos](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#when-a-secret-was-pushed).

## Lo que no debes hacer {#what-not-to-do}

- **No ejecutes git en la copia de agi, ni borres o muevas archivos ahí.** Puedes editar el texto de una página. Para quitar algo usa agi, por ejemplo `agi run prd remove <id>`. Un PRD, una página de sprint o una descripción que borras a mano se borra para todo tu equipo con el siguiente comando de agi.
- **No borres la carpeta `~/.local/share/agent-config/plan-repos` mientras uses agi.** Los cambios que todavía no se han subido solo están ahí. Antes de quitar agi, [revisa primero](../start/changes.md#what-stays).

Si la copia de una computadora está dañada, [crea una nueva](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#start-over-with-a-fresh-clone).

## Opciones de configuración del equipo {#settings-of-the-team}

El archivo `plan-repo.json` del repo de planes guarda los productos, el tipo de cada servidor de git, la duración de un sprint y la versión más antigua de agi que puede usarlo. Cámbialo en una copia que clones tú, y súbela. [La referencia](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-reference.md#settings-file) (en inglés) muestra todas las opciones del archivo.

Un plan que se usa durante meses junta muchos archivos pequeños. `agi run plan compact --plan <name>` los une, y el plan se lee igual. `--dry-run` muestra lo que haría.
