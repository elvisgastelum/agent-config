## Appendix A — Plantilla de PRD

```markdown
---
(frontmatter de 6.3)
---

# <Título>

## 1. Problema y por qué
> Palabras textuales del socio que lo pidió.

Qué problema resuelve, para quién y por qué ahora.

## 2. Resultado esperado
Qué cambia para el usuario cuando esto exista. Cómo sabremos que funcionó (algo observable o medible).

## 3. Alcance SaaS
todos los tenants | configurable por tenant | un solo tenant — y por qué.
Si es configurable: valor por defecto para tenants existentes.

## 4. Usuarios y permisos
Qué roles lo usan y qué puede hacer cada uno.

## 5. Reglas de negocio
### R1
**<nombre corto>**

<La regla en una oración.>
Ejemplo: Dado <situación>, cuando <acción>, entonces <resultado>.

### R2
**…**

## 6. Flujos y casos borde
Pasos del usuario en lenguaje de negocio (sin pantallas).
Casos borde: vacío, error, sin permiso, dos personas a la vez, dinero y redondeo, sin conexión (si aplica).

## 7. Fuera de alcance
Lo que explícitamente no hace esta versión.

## 8. Preguntas abiertas
- Q1 — <pregunta> · bloquea: R3 · responde: <quién>

## 9. Decisiones
| Fecha | Decisión | Por qué |
| --- | --- | --- |

## 10. Enlaces
Diseño (FigCraft/Figma) · Kaneo · MRs
```
