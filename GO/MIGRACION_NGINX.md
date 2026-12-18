# Guía de migración de KutBlog (PHP → Go)

Adaptada a tu servidor real:
- **VPS (`proxy-casa`):** `blog.comopiensodigo.com` → WireGuard (`10.0.0.1` → `10.0.0.2:80`).
- **Servidor en casa (`blog.comopiensodigo.conf`):** Nginx escuchando en `:80` con `root /var/www/html/comopiensodigo/blog`.

---

## 1. ¿Hay que cambiar algo en el VPS?
**No.** El VPS ya reenvía `blog.comopiensodigo.com` hacia `10.0.0.2:80`.

---

## 2. Compilar el binario de Go
En tu PC con Go instalado (`sudo pacman -S go` en Arch Linux):

```bash
cd /home/elav/Developer/KutStudio/GO/kutblog
go mod tidy
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o kutblog .
```

Esto genera un único binario estático `kutblog` con las plantillas y CSS embebidos.

---

## 3. Instalar en tu servidor en casa

1. Crea `/opt/kutblog` y copia el binario y la configuración:
   ```bash
   sudo mkdir -p /opt/kutblog
   sudo install -m 755 kutblog /opt/kutblog/kutblog
   sudo cp config.example.json /opt/kutblog/config.json
   ```
2. Edita `/opt/kutblog/config.json`:
   - `listen_addr`: `"127.0.0.1:8092"`
   - `data_dir`: `"/var/www/html/comopiensodigo/blog"` *(reutiliza directamente tu `config.json`, `content/articles/*.json`, `content/pages/*.json`, `content/users/*.json`, `media/` y `uploads/` actuales)*
   - `session_secret`: cambia el texto por una cadena aleatoria larga (`openssl rand -hex 32`).
3. Asegúrate de que `www-data` pueda leer/escribir `/var/www/html/comopiensodigo/blog/content` y `cache`:
   ```bash
   sudo chown -R www-data:www-data /var/www/html/comopiensodigo/blog/content /var/www/html/comopiensodigo/blog/cache
   ```
4. Instala y arranca el servicio `systemd`:
   ```bash
   sudo cp deploy/kutblog.service /etc/systemd/system/kutblog.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now kutblog
   sudo systemctl status kutblog
   ```

---

## 4. Cambio en Nginx (`/etc/nginx/sites-available/blog.comopiensodigo.conf`)

En [blog.comopiensodigo.conf](file:///home/elav/Developer/KutStudio/GO/Servidor/2026-12-14/etc/nginx/sites-available/blog.comopiensodigo.conf), sustituye el bloque `server { ... }` para que Nginx siga sirviendo `/media/` y `/uploads/` directamente desde disco y envíe todo lo demás (artículos, RSS, sitemap, `/admin/`, `/api/`) a Go en `127.0.0.1:8092`:

```nginx
server {
    listen 80;
    listen [::]:80;
    server_name blog.comopiensodigo.com;

    root /var/www/html/comopiensodigo/blog;
    client_max_body_size 2048M;

    access_log /var/log/nginx/blog.comopiensodigo.com.access.log;
    error_log  /var/log/nginx/blog.comopiensodigo.com.error.log;

    set_real_ip_from 10.0.0.1;
    real_ip_header X-Forwarded-For;
    real_ip_recursive on;

    location ~ /\. {
        deny all; access_log off; log_not_found off;
    }

    # Estáticos directos desde disco
    location ^~ /media/ {
        access_log off;
        expires 30d;
        add_header Cache-Control "public, immutable";
        add_header Accept-Ranges bytes;
        try_files $uri =404;
    }

    location ^~ /uploads/ {
        expires 30d;
        add_header Cache-Control "public, immutable";
        try_files $uri =404;
    }

    # Todo lo demás pasa al servidor Go
    location / {
        proxy_pass http://127.0.0.1:8092;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_read_timeout 120;
    }
}
```

### Segunda instancia: `systeminside.net` (`/etc/nginx/sites-available/systeminside.conf`)
Usa el mismo binario `/opt/kutblog/kutblog` con `/opt/kutblog/systeminside.json` escuchando en `127.0.0.1:8095`:

```nginx
server {
    listen 80;
    server_name systeminside.net www.systeminside.net;

    root /var/www/html/systeminside;
    client_max_body_size 2048M;

    access_log /var/log/nginx/systeminside.net.access.log;
    error_log  /var/log/nginx/systeminside.net.error.log;

    set_real_ip_from 10.0.0.1;
    real_ip_header X-Forwarded-For;
    real_ip_recursive on;

    location ~ /\.(?!well-known) {
        deny all; access_log off; log_not_found off;
    }

    location ^~ /media/ {
        access_log off;
        expires 30d;
        add_header Cache-Control "public, immutable";
        add_header Accept-Ranges bytes;
        try_files $uri =404;
    }

    location ^~ /uploads/ {
        expires 30d;
        add_header Cache-Control "public, immutable";
        try_files $uri =404;
    }

    location / {
        proxy_pass http://127.0.0.1:8095;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_read_timeout 120;
    }
}
```

Valida y recarga Nginx:
```bash
sudo nginx -t && sudo systemctl reload nginx
```
