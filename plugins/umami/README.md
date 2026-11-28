# Umami Analytics para KutBlog

Plugin que añade el script de seguimiento de [Umami](https://umami.is/) a todas
las páginas públicas de KutBlog.

## Instalación

1. Copia la carpeta `umami` dentro de `plugins/`.
2. Entra en **Admin → Plugins**.
3. Pulsa **Activar** en **Umami Analytics**.
4. Pulsa **Configurar** y rellena:
   - **URL del script:** por ejemplo `https://umami.tudominio.com/script.js`.
   - **Website ID:** el identificador del sitio que muestra Umami.
5. Guarda la configuración.

## Comportamiento

- El script se inserta antes de `</head>` en las páginas públicas.
- No se carga en `/admin`, `/install` ni en las APIs internas.
- No se inserta dos veces si la página ya contiene otro script de Umami.
- Al desactivar el plugin desde **Plugins**, el script deja de cargarse.
- La casilla **Activar el seguimiento** permite pausarlo sin desactivar el plugin.
- Las estadísticas nativas de KutBlog siguen funcionando de forma independiente.

## Almacenamiento

La configuración se guarda en:

```text
content/umami.json
```

Ejemplo:

```json
{
    "enabled": true,
    "script_url": "https://umami.tudominio.com/script.js",
    "website_id": "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
}
```

## Pruebas

```bash
podman run --rm -v "$PWD":/app:z -w /app docker.io/library/php:8.2-cli \
  php plugins/umami/tests/run.php
```
