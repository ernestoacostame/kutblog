# Estadísticas de contenido

Plugin propio de **Carlos M.** para KutBlog. No necesita Python, cron, JavaScript, servicios externos ni imágenes en disco. Requiere PHP 8.2 y los hooks del núcleo personalizado.

## Activación y uso

Añadir `estadisticas` a `active_plugins` en `config.json`, después de `personalizacion` y `secciones` (ya registrado en la copia local y en `config.ejemplo.json`). No tiene pantalla de ajustes.

Pegar estos shortcodes en el contenido HTML o Markdown de una entrada o página publicada:

```text
{{< content-stats-totales-por-anno >}}

{{< content-stats-grafico-totales-anno >}}

{{< content-stats-articulos-por-anno "2026" >}}
```

Son los mismos nombres que usa la etapa Hugo del blog, de modo que el mismo Markdown sirve en KutBlog y en un sitio Hugo. La sintaxis antigua sigue funcionando como alias y comparte el mismo renderizador:

```text
[content-stats-totales /]

[content-stats-grafico /]

[content-stats-articulos year="2026" /]
```

Cada nombre publicado se reconoce con su propia sintaxis: `{{< … >}}` solo acepta los nombres nuevos y `[…]` solo los cortos. Utilizar cada shortcode en su propio párrafo o línea separada por líneas en blanco. El año admite `"2026"` o `year="2026"`, en comillas simples o dobles, siempre cuatro dígitos ASCII exactos. Los atributos adicionales y las formas inválidas se conservan como texto sin ejecutarse. Los ejemplos dentro de `pre`, `code`, `textarea`, scripts, estilos, comentarios o atributos HTML tampoco se ejecutan, y la forma escapada `{{</* content-stats-totales-por-anno */>}}` se muestra tal cual.

Funciona con las rutas de páginas de Personalización, por ejemplo `/paginas/estadisticas-del-contenido` y `/paginas/estadisticas-por-ano`. No crea páginas ni cambia sus contenidos: insertar los shortcodes en las páginas deseadas desde el editor. Los años sin publicaciones muestran los doce meses a cero. Cada tarjeta incluye su propio título: no repetirlo con un encabezado Markdown inmediatamente antes del shortcode en las páginas de estadísticas.

## Datos y caché

Lee los JSON de `content/articles/` y de la carpeta de cada sección (`content/notas/`, `content/<clave>/`…) y cruza sus nombres de archivo con `content/secciones.json` y `content/secciones_config.json`, con la misma regla de sección predeterminada que Secciones. Cuenta solo `status: published` en `blog` o `notas`. Otras secciones, borradores, publicaciones programadas todavía sin publicar, páginas, papelera, JSON inválidos y fechas imposibles quedan excluidos. Las publicaciones programadas entran al ser publicadas por KutBlog, cuyo guardado limpia la caché.

Agrupa por `created_at`, conservando el año y mes de la fecha escrita (sin mover publicaciones al mes anterior por conversión a UTC). Los años activos son aquellos que tienen al menos una publicación; no incluyen años vacíos intermedios. `words` es un recuento aproximado Unicode del texto sin etiquetas HTML ni las llamadas activas a los shortcodes de estadísticas; las citas que aparecen dentro de bloques o de código en línea siguen contando como antes. Markdown puede incluir palabras procedentes de enlaces o código.

El primer uso crea `content/estadisticas_contenido.json` con esquema versionado, firma de fuentes, totales y desglose anual/mensual. La primera lectura de cada petición carga este JSON y comprueba dos pequeños hashes de Secciones y el mtime del directorio de artículos; no recorre las entradas. Los siguientes shortcodes reutilizan en memoria el resultado validado, sin releer archivos ni recalcular hashes. La invalidación elimina también esta memoria. No modifica los JSON originales.

El hook existente `content_cache_cleared` de `core/content.php` invalida el archivo tras guardar, editar, borrar, enviar a papelera y restaurar. También cubre movimientos masivos de Secciones. Se regenera una vez al terminar la petición, después de actualizar el mapa de Secciones, o antes si se solicita un shortcode en esa misma petición. Usa bloqueo compartido entre regeneradores e invalidadores y reemplazo atómico mediante archivo temporal. La caché corrupta se reconstruye automáticamente; si no hay permisos de escritura, calcula en memoria para servir la página.

Los cambios de los dos archivos de Secciones se detectan incluso si se hicieron fuera del panel. Si se editan artículos existentes directamente en disco, ejecutar la limpieza de caché de KutBlog o eliminar `content/estadisticas_contenido.json`; el mtime del directorio solo detecta altas y bajas, no cualquier modificación interna. El directorio `content/` debe ser escribible por PHP. El archivo `.lock` puede permanecer vacío. No desplegar la caché de otra instalación: se reconstruye con sus propios datos. No incluye estadísticas de visitas de Umami ni del contador nativo.

## Visibilidad desde Personalización

Plugins → Configurar → Personalización incluye el control **Mostrar estadísticas de contenido**, con formulario y `action=save_content_stats` propios, CSRF y los permisos del panel. Guarda su estado en `content/estadisticas_config.json` (`{"enabled": true|false}`); el plugin sigue activo y cargado, por lo que la caché, el recuento de palabras y los gráficos no cambian al apagarlo.

Sin ese archivo, o sin la clave `enabled`, el comportamiento es el anterior: las estadísticas se muestran. Al apagarlo, el filtro existente `theme_rendered_html` retira del HTML emitido los shortcodes válidos y sus gráficos, junto con el párrafo que solo los envolvía, y conserva el texto que los rodea. Los ejemplos dentro de `pre`, `code`, `textarea`, scripts, estilos, comentarios y atributos HTML no se tocan, ni tampoco los shortcodes inválidos, que siguen viéndose como texto. El contenido guardado conserva los shortcodes: al reactivar, las páginas se renderizan de nuevo sin editarlas. Apagar o encender no invalida `content/estadisticas_contenido.json`.

## Renderizado y temas

El filtro `theme_rendered_html` añadido en `core/theme.php` se aplica después de que el tema procese Markdown y antes de emitir el HTML, también cuando Personalización llama a `render_theme('single', ..., type=pages)`. Así cubre los ocho temas sin modificar sus plantillas. Las tarjetas usan un borde suave del tema, fondo gris translúcido y esquinas de 8 px. El subtítulo de la tabla resumen se alinea a la izquierda y sus separadores y las guías SVG usan gris translúcido. Las gráficas SVG incluyen títulos accesibles al pasar el ratón, valores positivos sobre cada barra con tipografía de 12 px y peso 600, y leyenda. Solo `content-stats-totales` muestra una tabla (cinco métricas); los dos shortcodes de gráficos muestran título y SVG con su leyenda, sin tabla inferior. El CSS está limitado a `.kb-stats`, hereda el texto del tema y adapta Blog/Notas a la preferencia de color y a `data-theme` del selector del sitio.

## Pruebas

Desde la raíz del proyecto:

```sh
php plugins/estadisticas/tests/run.php
```

Usa datos temporales e incluye cálculos, secciones predeterminadas y retiradas, doce meses, palabras Unicode, caché caliente/corrupta, cambios de sección, guardados con Secciones, renombrado, cambio de fecha/estado, papelera, restauración, borrado y regeneración al terminar una petición sin shortcodes. Verifica los tres shortcodes en HTML y Markdown, años inválidos, preservación de ejemplos/atributos y el renderizado real para entradas, páginas y la ruta de Personalización en un subproceso. La visibilidad se prueba sin archivo de ajuste (visible), al apagarla (texto conservado, shortcode y párrafo vacío retirados, ejemplos intactos, caché sin cambios) y al reactivarla.
