---
title: PRD
summary: Te entrevista sobre la solicitud de un socio y la escribe como especificación
source: eaa4d177aee8
---

## Qué cambia para ti {#what-changes-for-you}

Tienes `/prd`; en Codex escribes `$prd`. Convierte una solicitud en un [PRD](../start/glossary.md#prd), una página que dice qué debe cambiar y por qué, antes de que alguien planee cómo. Empieza con las palabras de la persona que lo pidió.

El agente pregunta por el problema, los usuarios, las reglas, los casos raros y lo que queda fuera, máximo cuatro preguntas a la vez, cada una con una respuesta recomendada.

Las reglas llevan número, como R1 y R2, y cada una tiene un ejemplo. Una regla conserva su número, así que los [tickets](../start/glossary.md#ticket) pueden apuntar a ella.

Necesitas un [repo de planes](../concepts/plan-repo.md): un solo repositorio de git para los planes y los PRD de tu equipo. agi guarda una copia local, hace commit de cada PRD y lo sube, aunque sea un borrador, para que tu equipo lo pueda leer de inmediato. Si dos personas toman el mismo número, el PRD que llega después recibe el siguiente.

Puedes editar un PRD tú: `agi run prd find PRD-BOOKINGS-001` muestra dónde está el archivo. Para quitar un PRD para todo el equipo, ejecuta `agi run prd remove PRD-BOOKINGS-001`.

## Un ejemplo {#an-example}

Escribes `/prd bookings` (el producto) y pegas: "Los miembros nos piden a cada rato una lista de sus viajes."

Después de las preguntas, `PRD-BOOKINGS-001` tiene esta regla. Los encabezados y la palabra `Ejemplo` están en español, como en la plantilla:

```md
### R1
**Sin reservaciones canceladas**

El archivo solo tiene las reservaciones que no se cancelaron.
Ejemplo: Una reservación cancelada no aparece en el archivo.
```

Antes de que el PRD esté listo, `agi run prd check <file>` debe pasar. Aquí avisa que a R2 le falta su línea de ejemplo y que la sección de lo que queda fuera está vacía. Salida abreviada:

```output
PRD-BOOKINGS-001-export.md:43: R2 (#r2): no Ejemplo line
PRD-BOOKINGS-001-export.md:50: out of scope: section is empty
```

Después de las correcciones y una revisión, el estado pasa a listo. Entonces `/planning PRD-BOOKINGS-001` lo divide en tickets que nombran su regla, como `(R1)`.

## Opciones de configuración {#settings}

No hay nada que configurar. Los productos vienen del repo de planes; `agi run products list` los muestra.

## Funciona bien con {#works-well-with}

[Planeación](../items/planning.md), instalado con el mismo [alcance](../start/glossary.md#scope), recibe un PRD listo. [Sprint](../items/sprint.md) elige entre los que están listos. Consulta [De las solicitudes a los sprints](../workflows/requests-to-sprints.md).

## Cuando parece que no funciona {#when-it-seems-not-to-work}

**"is not connected to a plan repo".** El mensaje dice que no hay un repo de planes conectado y nombra el comando, `agi run plan repo connect`. Ejecútalo en una terminal tuya: la primera vez, agi te pide confirmar la dirección.

**Faltan tus PRD de un agi anterior.** Se guardaban en un repositorio para cada producto. agi todavía los encuentra y los muestra donde no hay un repo de planes conectado. `agi run plan move --pages --dry-run` muestra lo que copiaría al repo de planes, y sin `--dry-run` sí copia. Los archivos anteriores se quedan.

**`/planning` se detiene ante un borrador.** El PRD todavía no está listo. Sigue con `/prd PRD-BOOKINGS-001`.

**No quiere cambiar código.** En Claude Code, una [protección](../start/glossary.md#guard) solo deja que una sesión de `/prd` cambie PRD. Inicia una sesión nueva para otro trabajo.

**agi no comparte el PRD y señala una línea.** Esa línea parece una contraseña o una llave. Quítala.
