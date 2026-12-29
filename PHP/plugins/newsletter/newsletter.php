<?php
// KutBlog - Newsletter System (Double Opt-In, SMTP delivery, Broadcast on Publish)
// Inspired by quireINK's clean architecture and zero-spam compliance

if (!defined('ROOT_PATH')) {
    require_once dirname(__DIR__) . '/core/config.php';
}

function newsletter_dir(): string {
    $dir = CONTENT_PATH . '/newsletter';
    if (!is_dir($dir)) {
        @mkdir($dir, 0755, true);
        @file_put_contents($dir . '/.htaccess', "Deny from all\n");
    }
    return $dir;
}

function newsletter_file(): string {
    return newsletter_dir() . '/subscribers.json';
}

function newsletter_config(): array {
    $cfg = cms_config();
    return $cfg['smtp'] ?? [
        'enabled'    => false,
        'host'       => '',
        'port'       => 587,
        'secure'     => 'tls', // 'tls', 'ssl', or 'none'
        'user'       => '',
        'pass'       => '',
        'from_email' => '',
        'from_name'  => $cfg['site_title'] ?? 'KutBlog',
    ];
}

function newsletter_save_config(array $smtp): bool {
    $cfg = cms_config();
    $cfg['smtp'] = array_merge($cfg['smtp'] ?? [], $smtp);
    $ok = file_put_contents(CONFIG_FILE, json_encode($cfg, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE)) !== false;
    cms_config(true); // refresh in-request cache
    return $ok;
}

function newsletter_default_blocked_domains(): array {
    return [
        'columeds.us', 'mailinator.com', 'guerrillamail.com', 'guerrillamail.org',
        'sharklasers.com', 'tempmail.com', 'temp-mail.org', '10minutemail.com',
        'yopmail.com', 'trashmail.com', 'dispostable.com', 'getnada.com',
        'maildrop.cc', 'mohmal.com', 'fakeinbox.com', 'throwawaymail.com',
    ];
}

function newsletter_security_config(): array {
    $cfg = cms_config();
    $sec = $cfg['newsletter_security'] ?? [];
    return array_merge([
        'pow_difficulty'       => 4,
        'min_submit_seconds'   => 3,
        'ip_max_attempts'      => 3,
        'ip_window_seconds'    => 600,
        'global_max_per_10min' => 15,
        'global_max_per_hour'  => 40,
        'block_disposable'     => true,
        'blocked_domains'      => newsletter_default_blocked_domains(),
        'turnstile_enabled'    => false,
        'turnstile_site_key'   => '',
        'turnstile_secret_key' => '',
    ], is_array($sec) ? $sec : []);
}

function newsletter_save_security_config(array $sec): bool {
    $cfg = cms_config();
    $cfg['newsletter_security'] = array_merge(newsletter_security_config(), $sec);
    $ok = file_put_contents(CONFIG_FILE, json_encode($cfg, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE)) !== false;
    cms_config(true);
    return $ok;
}

function newsletter_get_subscribers(): array {
    $file = newsletter_file();
    if (!file_exists($file)) return [];
    $data = json_decode((string)file_get_contents($file), true);
    return is_array($data) ? $data : [];
}

function newsletter_save_subscribers(array $subs): bool {
    $file = newsletter_file();
    return file_put_contents($file, json_encode($subs, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE), LOCK_EX) !== false;
}

/**
 * Socket-based SMTP mailer supporting STARTTLS and SSL
 */
function newsletter_smtp_send(array $smtp, string $to, string $subject, string $htmlBody, array $headers = []): array {
    $host = trim($smtp['host'] ?? '');
    $port = (int)($smtp['port'] ?? 587);
    $user = trim($smtp['user'] ?? '');
    $pass = (string)($smtp['pass'] ?? '');
    $secure = strtolower(trim($smtp['secure'] ?? 'tls'));
    $fromEmail = trim($smtp['from_email'] ?? '') ?: ($user ?: 'no-reply@' . ($_SERVER['SERVER_NAME'] ?? 'localhost'));
    $fromName  = trim($smtp['from_name'] ?? '') ?: 'KutBlog';

    if (empty($host)) {
        return ['ok' => false, 'error' => 'smtp_not_configured'];
    }

    $socketHost = ($secure === 'ssl') ? "ssl://{$host}" : $host;
    $errno = 0;
    $errstr = '';
    $timeout = 10;

    $socket = @fsockopen($socketHost, $port, $errno, $errstr, $timeout);
    if (!$socket) {
        return ['ok' => false, 'error' => "No se pudo conectar a {$host}:{$port} ({$errstr})"];
    }

    stream_set_timeout($socket, $timeout);

    $readResp = function() use ($socket): string {
        $resp = '';
        while ($line = fgets($socket, 515)) {
            $resp .= $line;
            if (isset($line[3]) && $line[3] === ' ') break;
        }
        return $resp;
    };

    $sendCmd = function(string $cmd, array $expectedCodes) use ($socket, $readResp): array {
        fputs($socket, $cmd . "\r\n");
        $resp = $readResp();
        $code = (int)substr($resp, 0, 3);
        if (!in_array($code, $expectedCodes)) {
            return ['ok' => false, 'resp' => $resp, 'code' => $code];
        }
        return ['ok' => true, 'resp' => $resp, 'code' => $code];
    };

    $greeting = $readResp();
    if ((int)substr($greeting, 0, 3) !== 220) {
        fclose($socket);
        return ['ok' => false, 'error' => "Respuesta de servidor inválida: {$greeting}"];
    }

    $clientDomain = $_SERVER['SERVER_NAME'] ?? 'localhost';
    $ehlo = $sendCmd("EHLO {$clientDomain}", [250]);
    if (!$ehlo['ok']) {
        $ehlo = $sendCmd("HELO {$clientDomain}", [250]);
        if (!$ehlo['ok']) {
            fclose($socket);
            return ['ok' => false, 'error' => "EHLO falló: {$ehlo['resp']}"];
        }
    }

    // STARTTLS if requested and not already ssl://
    if ($secure === 'tls' && $port !== 465) {
        $tls = $sendCmd("STARTTLS", [220]);
        if ($tls['ok']) {
            $crypto = @stream_socket_enable_crypto($socket, true, STREAM_CRYPTO_METHOD_TLS_CLIENT);
            if (!$crypto) {
                fclose($socket);
                return ['ok' => false, 'error' => 'Fallo al iniciar handshake TLS'];
            }
            // Re-EHLO after TLS negotiation
            $sendCmd("EHLO {$clientDomain}", [250]);
        }
    }

    // AUTH LOGIN if credentials provided
    if ($user !== '' && $pass !== '') {
        $auth = $sendCmd("AUTH LOGIN", [334]);
        if (!$auth['ok']) {
            fclose($socket);
            return ['ok' => false, 'error' => "AUTH LOGIN no soportado: {$auth['resp']}"];
        }
        $uResp = $sendCmd(base64_encode($user), [334]);
        if (!$uResp['ok']) {
            fclose($socket);
            return ['ok' => false, 'error' => "Usuario rechazado: {$uResp['resp']}"];
        }
        $pResp = $sendCmd(base64_encode($pass), [235]);
        if (!$pResp['ok']) {
            fclose($socket);
            return ['ok' => false, 'error' => "Contraseña rechazada: {$pResp['resp']}"];
        }
    }

    // MAIL FROM & RCPT TO
    $fromCmd = $sendCmd("MAIL FROM:<{$fromEmail}>", [250]);
    if (!$fromCmd['ok']) {
        fclose($socket);
        return ['ok' => false, 'error' => "MAIL FROM falló: {$fromCmd['resp']}"];
    }

    $toCmd = $sendCmd("RCPT TO:<{$to}>", [250, 251]);
    if (!$toCmd['ok']) {
        fclose($socket);
        return ['ok' => false, 'error' => "RCPT TO falló: {$toCmd['resp']}"];
    }

    // DATA
    $dataCmd = $sendCmd("DATA", [354]);
    if (!$dataCmd['ok']) {
        fclose($socket);
        return ['ok' => false, 'error' => "DATA falló: {$dataCmd['resp']}"];
    }

    $msgHeaders = [
        "From: =?UTF-8?B?" . base64_encode($fromName) . "?= <{$fromEmail}>",
        "To: <{$to}>",
        "Subject: =?UTF-8?B?" . base64_encode($subject) . "?=",
        "Date: " . date('r'),
        "MIME-Version: 1.0",
        "Content-Type: text/html; charset=UTF-8",
        "Content-Transfer-Encoding: 8bit",
        "X-Mailer: KutBlog-Newsletter/2.0"
    ];
    foreach ($headers as $k => $v) {
        $msgHeaders[] = "{$k}: {$v}";
    }

    $rawMessage = implode("\r\n", $msgHeaders) . "\r\n\r\n" . $htmlBody . "\r\n.\r\n";
    fputs($socket, $rawMessage);
    $finalResp = $readResp();
    $sendCmd("QUIT", [221]);
    fclose($socket);

    if ((int)substr($finalResp, 0, 3) === 250) {
        return ['ok' => true, 'error' => ''];
    }
    return ['ok' => false, 'error' => "Error al enviar mensaje: {$finalResp}"];
}

/**
 * Universal sendMail: uses SMTP if enabled, otherwise falls back to mail()
 */
function newsletter_send_mail(string $to, string $subject, string $htmlBody, array $headers = []): array {
    $smtp = newsletter_config();
    if (!empty($smtp['enabled']) && !empty($smtp['host'])) {
        return newsletter_smtp_send($smtp, $to, $subject, $htmlBody, $headers);
    }

    // Fallback to PHP mail()
    $fromEmail = trim($smtp['from_email'] ?? '') ?: 'no-reply@' . ($_SERVER['SERVER_NAME'] ?? 'localhost');
    $fromName  = trim($smtp['from_name'] ?? '') ?: 'KutBlog';

    $mailHeaders = [
        "MIME-Version: 1.0",
        "Content-Type: text/html; charset=UTF-8",
        "From: =?UTF-8?B?" . base64_encode($fromName) . "?= <{$fromEmail}>",
        "Reply-To: <{$fromEmail}>",
        "X-Mailer: KutBlog-Newsletter/2.0"
    ];
    foreach ($headers as $k => $v) {
        $mailHeaders[] = "{$k}: {$v}";
    }

    $sent = @mail($to, '=?UTF-8?B?' . base64_encode($subject) . '?=', $htmlBody, implode("\r\n", $mailHeaders));
    return ['ok' => (bool)$sent, 'error' => $sent ? '' : 'mail_function_failed'];
}

/**
 * Validate that an email domain has MX or A DNS records
 */
function newsletter_validate_email_domain(string $email): bool {
    $atPos = strrpos($email, '@');
    if ($atPos === false) {
        return false;
    }
    $domain = strtolower(trim(substr($email, $atPos + 1)));
    if ($domain === '' || strpos($domain, '.') === false) {
        return false;
    }
    if (!function_exists('checkdnsrr')) {
        return true;
    }
    $ascii = function_exists('idn_to_ascii') ? (idn_to_ascii($domain) ?: $domain) : $domain;
    return @checkdnsrr($ascii, 'MX') || @checkdnsrr($ascii, 'A');
}

/**
 * Secret key for stateless signed antibot tokens
 */
function newsletter_antibot_secret(): string {
    $dir = newsletter_dir();
    if (!is_dir($dir)) {
        @mkdir($dir, 0755, true);
    }
    $keyFile = $dir . '/antibot.key';
    if (file_exists($keyFile)) {
        $k = trim((string)@file_get_contents($keyFile));
        if (strlen($k) >= 32) {
            return $k;
        }
    }
    $k = bin2hex(random_bytes(32));
    @file_put_contents($keyFile, $k);
    @chmod($keyFile, 0600);
    return $k;
}

/**
 * Resolve real client IP (supporting Cloudflare / reverse proxies)
 */
function newsletter_client_ip(): string {
    foreach (['HTTP_CF_CONNECTING_IP', 'HTTP_X_REAL_IP', 'REMOTE_ADDR'] as $hdr) {
        if (!empty($_SERVER[$hdr])) {
            $ip = trim(explode(',', (string)$_SERVER[$hdr])[0]);
            if (filter_var($ip, FILTER_VALIDATE_IP)) {
                return $ip;
            }
        }
    }
    return 'unknown';
}

/**
 * Check if email domain is in the blocked/disposable list
 */
function newsletter_is_blocked_domain(string $email): bool {
    $atPos = strrpos($email, '@');
    if ($atPos === false) return true;
    $domain = strtolower(trim(substr($email, $atPos + 1)));
    if ($domain === '') return true;

    $sec = newsletter_security_config();
    if (empty($sec['block_disposable'])) {
        return false;
    }
    $blocked = array_map(static fn($d) => strtolower(trim((string)$d)), (array)($sec['blocked_domains'] ?? []));
    $blocked = array_filter($blocked, static fn($d) => $d !== '');
    if (in_array($domain, $blocked, true)) {
        return true;
    }
    // Match subdomains of blocked domains
    foreach ($blocked as $bd) {
        if (str_ends_with($domain, '.' . $bd)) {
            return true;
        }
    }
    return false;
}

/**
 * Verify Cloudflare Turnstile token if enabled
 */
function newsletter_verify_turnstile(string $token, string $ip = ''): ?string {
    $sec = newsletter_security_config();
    if (empty($sec['turnstile_enabled'])) {
        return null;
    }
    $secret = trim((string)($sec['turnstile_secret_key'] ?? ''));
    if ($secret === '') {
        return null;
    }
    $token = trim($token);
    if ($token === '') {
        return 'Por favor completa la verificación de seguridad (Turnstile).';
    }
    $postData = http_build_query([
        'secret'   => $secret,
        'response' => $token,
        'remoteip' => $ip,
    ]);
    $ctx = stream_context_create([
        'http' => [
            'method'  => 'POST',
            'header'  => "Content-Type: application/x-www-form-urlencoded\r\n",
            'content' => $postData,
            'timeout' => 6,
        ],
    ]);
    $resp = @file_get_contents('https://challenges.cloudflare.com/turnstile/v0/siteverify', false, $ctx);
    if ($resp === false) {
        return 'No se pudo validar Turnstile. Inténtalo de nuevo.';
    }
    $json = json_decode($resp, true);
    if (empty($json['success'])) {
        return 'Verificación Turnstile inválida o expirada. Inténtalo de nuevo.';
    }
    return null;
}

/**
 * Create a signed math + Proof-of-Work antibot challenge
 */
function newsletter_create_challenge(): array {
    $sec = newsletter_security_config();
    $difficulty = max(0, min(5, (int)($sec['pow_difficulty'] ?? 4)));
    $words = [1 => 'uno', 2 => 'dos', 3 => 'tres', 4 => 'cuatro', 5 => 'cinco', 6 => 'seis', 7 => 'siete', 8 => 'ocho', 9 => 'nueve'];
    $op = random_int(0, 1); // 0 = suma, 1 = resta
    if ($op === 0) {
        $a = random_int(2, 9);
        $b = random_int(1, 9);
        $expected = $a + $b;
        $question = $words[$a] . ' + ' . $b;
    } else {
        $b = random_int(1, 5);
        $a = random_int($b + 1, 9);
        $expected = $a - $b;
        $question = $a . ' - ' . $words[$b];
    }
    $ts = time();
    $nonce = bin2hex(random_bytes(8));
    $payload = base64_encode(json_encode([
        'ans' => $expected,
        'ts'  => $ts,
        'n'   => $nonce,
        'd'   => $difficulty,
    ]));
    $sig = hash_hmac('sha256', $payload, newsletter_antibot_secret());
    return [
        'token'      => $payload . '.' . $sig,
        'question'   => $question,
        'difficulty' => $difficulty,
    ];
}

/**
 * Verify signed antibot challenge (HMAC, min submit time, expiry, PoW, one-time nonce, math answer)
 */
function newsletter_verify_challenge(string $token, string $answer, string $powNonce = ''): ?string {
    $sec = newsletter_security_config();
    $minSec = max(1, (int)($sec['min_submit_seconds'] ?? 3));

    $token = trim($token);
    $answer = trim($answer);
    $powNonce = trim($powNonce);
    if ($token === '' || strpos($token, '.') === false) {
        return 'Falta la verificación antibot. Recarga la página e inténtalo de nuevo.';
    }
    [$payload, $sig] = explode('.', $token, 2);
    $expectedSig = hash_hmac('sha256', $payload, newsletter_antibot_secret());
    if (!hash_equals($expectedSig, $sig)) {
        return 'Verificación antibot no válida. Recarga la página e inténtalo de nuevo.';
    }
    $data = json_decode((string)base64_decode($payload, true), true);
    if (!is_array($data) || !isset($data['ans'], $data['ts'], $data['n'])) {
        return 'Token antibot corrupto. Inténtalo de nuevo.';
    }
    $now = time();
    $age = $now - (int)$data['ts'];
    if ($age < $minSec) {
        return 'Envío demasiado rápido. Espera un momento e inténtalo de nuevo.';
    }
    if ($age > 900) {
        return 'La verificación antibot ha expirado. Se generó una nueva pregunta, inténtalo de nuevo.';
    }
    $difficulty = (int)($data['d'] ?? 0);
    if ($difficulty > 0) {
        if ($powNonce === '' || !preg_match('/^[a-zA-Z0-9_-]{1,32}$/', $powNonce)) {
            return 'Falta la prueba de verificación del navegador. Recarga e inténtalo de nuevo.';
        }
        $hash = hash('sha256', $payload . ':' . $powNonce);
        if (strncmp($hash, str_repeat('0', $difficulty), $difficulty) !== 0) {
            return 'Prueba de verificación antibot inválida. Inténtalo de nuevo.';
        }
    }
    if ($answer === '' || !preg_match('/^-?\d+$/', $answer) || (int)$answer !== (int)$data['ans']) {
        return 'Respuesta incorrecta en la verificación antibot.';
    }

    // One-time nonce check to prevent replay attacks
    $nonceFile = newsletter_dir() . '/nonces.json';
    $nonces = file_exists($nonceFile) ? (json_decode((string)@file_get_contents($nonceFile), true) ?: []) : [];
    foreach ($nonces as $n => $exp) {
        if ((int)$exp < $now) {
            unset($nonces[$n]);
        }
    }
    $nonce = (string)$data['n'];
    if (isset($nonces[$nonce])) {
        return 'Esta verificación ya fue utilizada. Inténtalo con la nueva pregunta.';
    }
    $nonces[$nonce] = (int)$data['ts'] + 900;
    @file_put_contents($nonceFile, json_encode($nonces), LOCK_EX);

    return null;
}

/**
 * Global + per-IP rate limiter for public subscription attempts
 */
function newsletter_check_global_rate_limit(): bool {
    $sec = newsletter_security_config();
    $max10m = max(1, (int)($sec['global_max_per_10min'] ?? 15));
    $max1h  = max(1, (int)($sec['global_max_per_hour'] ?? 40));

    $dir = newsletter_dir();
    if (!is_dir($dir)) @mkdir($dir, 0755, true);
    $file = $dir . '/global_ratelimit.json';
    $now = time();
    $timestamps = file_exists($file) ? (json_decode((string)@file_get_contents($file), true) ?: []) : [];
    $timestamps = array_values(array_filter((array)$timestamps, static fn($t) => ($now - (int)$t) < 3600));

    $in10m = count(array_filter($timestamps, static fn($t) => ($now - (int)$t) < 600));
    if ($in10m >= $max10m || count($timestamps) >= $max1h) {
        @file_put_contents($file, json_encode($timestamps), LOCK_EX);
        return false;
    }
    $timestamps[] = $now;
    @file_put_contents($file, json_encode($timestamps), LOCK_EX);
    return true;
}

/**
 * Simple IP-based rate limiter for public subscription attempts
 */
function newsletter_check_rate_limit(string $ip, int $maxAttempts = 5, int $windowSeconds = 600): bool {
    $ip = trim($ip) ?: 'unknown';
    $dir = newsletter_dir();
    if (!is_dir($dir)) {
        @mkdir($dir, 0755, true);
    }
    $file = $dir . '/ratelimit.json';
    $now = time();
    $data = file_exists($file) ? (json_decode((string)@file_get_contents($file), true) ?: []) : [];

    foreach ($data as $k => $timestamps) {
        $filtered = array_values(array_filter((array)$timestamps, static fn($t) => ($now - (int)$t) < $windowSeconds));
        if (empty($filtered)) {
            unset($data[$k]);
        } else {
            $data[$k] = $filtered;
        }
    }

    $attempts = $data[$ip] ?? [];
    if (count($attempts) >= $maxAttempts) {
        @file_put_contents($file, json_encode($data), LOCK_EX);
        return false;
    }

    $attempts[] = $now;
    $data[$ip] = $attempts;
    @file_put_contents($file, json_encode($data), LOCK_EX);
    return true;
}

/**
 * Add subscriber with Double Opt-In
 */
function newsletter_add_subscriber(string $email, string $name = ''): array {
    $email = strtolower(trim($email));
    $name = trim($name);
    if (!filter_var($email, FILTER_VALIDATE_EMAIL)) {
        return ['ok' => false, 'error' => 'Correo electrónico no válido'];
    }
    if (newsletter_is_blocked_domain($email)) {
        return ['ok' => false, 'error' => 'No se permiten direcciones de correo temporales o bloqueadas.'];
    }
    if (!newsletter_validate_email_domain($email)) {
        return ['ok' => false, 'error' => 'El dominio del correo electrónico no existe o no acepta correos.'];
    }

    $subs = newsletter_get_subscribers();
    $now = time();
    $existingKey = null;

    foreach ($subs as $k => $sub) {
        if (strtolower($sub['email']) === $email) {
            $existingKey = $k;
            break;
        }
    }

    if ($existingKey && $subs[$existingKey]['status'] === 'confirmed') {
        if (!empty($name) && empty($subs[$existingKey]['name'])) {
            $subs[$existingKey]['name'] = $name;
            newsletter_save_subscribers($subs);
        }
        return ['ok' => true, 'already_confirmed' => true, 'message' => '¡Ya estás suscrito a nuestro boletín!'];
    }

    // Anti-bombing cooldown: 1 confirm email per 15 minutes per address
    if ($existingKey && !empty($subs[$existingKey]['confirm_sent_at'])) {
        if ($now - $subs[$existingKey]['confirm_sent_at'] < 900) {
            return ['ok' => true, 'cooldown' => true, 'message' => 'Ya hemos enviado un correo de confirmación recientemente. Por favor, revisa tu bandeja de entrada o spam.'];
        }
    }

    $token = $existingKey ? ($subs[$existingKey]['token'] ?? bin2hex(random_bytes(16))) : bin2hex(random_bytes(16));
    $key = $existingKey ?: ('sub_' . substr(md5($email), 0, 10));

    $subs[$key] = [
        'email'           => $email,
        'name'            => $name ?: ($existingKey ? ($subs[$existingKey]['name'] ?? '') : ''),
        'status'          => 'pending',
        'token'           => $token,
        'created_at'      => $existingKey ? $subs[$existingKey]['created_at'] : date('Y-m-d H:i:s'),
        'confirm_sent_at' => $now,
    ];
    newsletter_save_subscribers($subs);

    // Send confirmation email
    $confirmUrl = rtrim(base_url(), '/') . '/api/subscribe.php?confirm=' . urlencode($token);
    $unsubUrl   = rtrim(base_url(), '/') . '/api/subscribe.php?unsubscribe=' . urlencode($token);
    $subject    = 'Confirma tu suscripción a ' . (cms_config()['site_title'] ?? 'KutBlog');
    $html       = newsletter_render_confirm_email($email, $confirmUrl);

    newsletter_send_mail($email, $subject, $html, [
        'List-Unsubscribe' => "<{$unsubUrl}>"
    ]);

    return ['ok' => true, 'message' => '¡Te hemos enviado un correo de confirmación! Haz clic en el enlace del mensaje para activar tu suscripción.'];
}

/**
 * Confirm subscriber token
 */
function newsletter_confirm_token(string $token): ?array {
    $token = trim($token);
    if ($token === '') return null;

    $subs = newsletter_get_subscribers();
    foreach ($subs as $k => &$sub) {
        if (($sub['token'] ?? '') === $token) {
            $sub['status'] = 'confirmed';
            $sub['confirmed_at'] = date('Y-m-d H:i:s');
            newsletter_save_subscribers($subs);
            return $sub;
        }
    }
    return null;
}

/**
 * Unsubscribe subscriber token
 */
function newsletter_unsubscribe_token(string $token): bool {
    $token = trim($token);
    if ($token === '') return false;

    $subs = newsletter_get_subscribers();
    foreach ($subs as $k => &$sub) {
        if (($sub['token'] ?? '') === $token) {
            $sub['status'] = 'unsubscribed';
            $sub['unsubscribed_at'] = date('Y-m-d H:i:s');
            return newsletter_save_subscribers($subs);
        }
    }
    return false;
}

/**
 * Delete a subscriber
 */
function newsletter_delete_subscriber(string $email): bool {
    return newsletter_delete_subscribers([$email]) > 0;
}

/**
 * Delete multiple subscribers in bulk
 */
function newsletter_delete_subscribers(array $emails): int {
    $targets = [];
    foreach ($emails as $e) {
        $norm = strtolower(trim((string)$e));
        if ($norm !== '') {
            $targets[$norm] = true;
        }
    }
    if (empty($targets)) return 0;

    $subs = newsletter_get_subscribers();
    $removed = 0;
    foreach ($subs as $k => $sub) {
        $em = strtolower(trim((string)($sub['email'] ?? '')));
        if ($em !== '' && isset($targets[$em])) {
            unset($subs[$k]);
            $removed++;
        }
    }
    if ($removed > 0) {
        newsletter_save_subscribers($subs);
    }
    return $removed;
}

/**
 * Purge pending subscribers (all or older than N days)
 */
function newsletter_purge_pending(int $olderThanDays = 0): int {
    $subs = newsletter_get_subscribers();
    $cutoff = $olderThanDays > 0 ? (time() - ($olderThanDays * 86400)) : null;
    $removed = 0;
    foreach ($subs as $k => $sub) {
        if (($sub['status'] ?? '') !== 'pending') {
            continue;
        }
        if ($cutoff !== null) {
            $created = strtotime((string)($sub['created_at'] ?? '')) ?: 0;
            if ($created > $cutoff) {
                continue;
            }
        }
        unset($subs[$k]);
        $removed++;
    }
    if ($removed > 0) {
        newsletter_save_subscribers($subs);
    }
    return $removed;
}

/**
 * Import subscribers from CSV content (Substack, Mailchimp, Ghost, or generic CSV)
 */
function newsletter_import_subscribers_csv(string $csvContent, bool $autoConfirm = true, bool $updateExisting = true): array {
    // Strip UTF-8 BOM if present
    if (str_starts_with($csvContent, "\xEF\xBB\xBF")) {
        $csvContent = substr($csvContent, 3);
    }
    $csvContent = trim($csvContent);
    if ($csvContent === '') {
        return ['ok' => false, 'error' => 'El archivo o contenido CSV está vacío.'];
    }

    // Detect delimiter using the first non-empty line
    $firstLine = strtok($csvContent, "\r\n");
    $delimiters = [',', ';', "\t"];
    $counts = [];
    foreach ($delimiters as $d) {
        $counts[$d] = substr_count($firstLine, $d);
    }
    arsort($counts);
    $delimiter = array_key_first($counts) ?: ',';
    if (($counts[$delimiter] ?? 0) === 0) {
        $delimiter = ',';
    }

    $stream = fopen('php://memory', 'r+');
    fwrite($stream, $csvContent);
    rewind($stream);

    // Read first row to detect headers
    $firstRow = fgetcsv($stream, 0, $delimiter);
    if ($firstRow === false || empty($firstRow)) {
        fclose($stream);
        return ['ok' => false, 'error' => 'No se pudieron leer filas del archivo CSV.'];
    }

    $emailCol = null;
    $nameCol = null;
    $dateCol = null;
    $cancelDateCol = null;
    $typeCol = null;

    $hasHeader = false;
    foreach ($firstRow as $idx => $val) {
        $clean = strtolower(trim($val, "\"' \t\n\r\0\x0B"));
        if ($emailCol === null && (
            $clean === 'email' || $clean === 'e-mail' || $clean === 'correo' || $clean === 'mail' ||
            str_contains($clean, 'email') || str_contains($clean, 'correo')
        )) {
            $emailCol = $idx;
            $hasHeader = true;
        } elseif ($nameCol === null && (
            $clean === 'name' || $clean === 'nombre' || $clean === 'full name' ||
            $clean === 'first name' || $clean === 'subscriber name'
        )) {
            $nameCol = $idx;
            $hasHeader = true;
        } elseif ($dateCol === null && (
            $clean === 'start date' || $clean === 'date' || $clean === 'fecha' ||
            $clean === 'created_at' || $clean === 'created at' || $clean === 'subscription date'
        )) {
            $dateCol = $idx;
            $hasHeader = true;
        } elseif ($cancelDateCol === null && (
            $clean === 'cancel date' || $clean === 'canceled at' || $clean === 'cancelled at' ||
            $clean === 'unsubscribe date' || $clean === 'fecha baja'
        )) {
            $cancelDateCol = $idx;
            $hasHeader = true;
        } elseif ($typeCol === null && (
            $clean === 'type' || $clean === 'tipo' || $clean === 'status' || $clean === 'estado'
        )) {
            $typeCol = $idx;
            $hasHeader = true;
        }
    }

    // If first row didn't look like a header (e.g. contains an actual email), treat it as a data row
    $rowsToProcess = [];
    if (!$hasHeader || filter_var(trim($firstRow[$emailCol ?? 0] ?? ''), FILTER_VALIDATE_EMAIL)) {
        // No header: assume col 0 is email, col 1 is name (if available)
        $emailCol = 0;
        $nameCol = (count($firstRow) > 1) ? 1 : null;
        $rowsToProcess[] = $firstRow;
    }

    while (($r = fgetcsv($stream, 0, $delimiter)) !== false) {
        if (!empty($r) && array_filter($r, fn($v) => trim($v) !== '')) {
            $rowsToProcess[] = $r;
        }
    }
    fclose($stream);

    if (empty($rowsToProcess)) {
        return ['ok' => false, 'error' => 'No se encontraron registros de suscriptores para importar.'];
    }

    $subs = newsletter_get_subscribers();
    $imported = 0;
    $updated = 0;
    $skipped = 0;
    $invalid = 0;

    foreach ($rowsToProcess as $row) {
        $email = '';
        if ($emailCol !== null && isset($row[$emailCol])) {
            $email = strtolower(trim($row[$emailCol]));
        }

        // Fallback: search row for an email address if emailCol failed
        if (!filter_var($email, FILTER_VALIDATE_EMAIL)) {
            $foundEmail = false;
            foreach ($row as $cell) {
                $cellTrim = strtolower(trim($cell));
                if (filter_var($cellTrim, FILTER_VALIDATE_EMAIL)) {
                    $email = $cellTrim;
                    $foundEmail = true;
                    break;
                }
            }
            if (!$foundEmail) {
                $invalid++;
                continue;
            }
        }

        $name = ($nameCol !== null && isset($row[$nameCol])) ? trim($row[$nameCol]) : '';
        
        // Parse date
        $dateRaw = ($dateCol !== null && isset($row[$dateCol])) ? trim($row[$dateCol]) : '';
        $createdAt = date('Y-m-d H:i:s');
        if (!empty($dateRaw)) {
            $ts = strtotime($dateRaw);
            if ($ts !== false && $ts > 0) {
                $createdAt = date('Y-m-d H:i:s', $ts);
            }
        }

        // Check if canceled/unsubscribed
        $isCancelled = false;
        if ($cancelDateCol !== null && !empty(trim($row[$cancelDateCol] ?? ''))) {
            $isCancelled = true;
        }
        if ($typeCol !== null && in_array(strtolower(trim($row[$typeCol] ?? '')), ['cancel', 'cancelled', 'canceled', 'unsubscribed', 'baja'], true)) {
            $isCancelled = true;
        }

        $targetStatus = $isCancelled ? 'unsubscribed' : ($autoConfirm ? 'confirmed' : 'pending');

        // Check if existing subscriber
        $existingKey = null;
        foreach ($subs as $k => $s) {
            if (strtolower($s['email']) === $email) {
                $existingKey = $k;
                break;
            }
        }

        if ($existingKey !== null) {
            if ($updateExisting) {
                $changed = false;
                if (!empty($name) && (empty($subs[$existingKey]['name']) || $subs[$existingKey]['name'] !== $name)) {
                    $subs[$existingKey]['name'] = $name;
                    $changed = true;
                }
                if ($subs[$existingKey]['status'] === 'pending' && $autoConfirm && !$isCancelled) {
                    $subs[$existingKey]['status'] = 'confirmed';
                    $subs[$existingKey]['confirmed_at'] = $createdAt;
                    $changed = true;
                } elseif ($isCancelled && $subs[$existingKey]['status'] !== 'unsubscribed') {
                    $subs[$existingKey]['status'] = 'unsubscribed';
                    $subs[$existingKey]['unsubscribed_at'] = date('Y-m-d H:i:s');
                    $changed = true;
                }
                if ($changed) {
                    $updated++;
                } else {
                    $skipped++;
                }
            } else {
                $skipped++;
            }
            continue;
        }

        // New subscriber
        $token = bin2hex(random_bytes(16));
        $key = 'sub_' . substr(md5($email), 0, 10);

        $subs[$key] = [
            'email'           => $email,
            'name'            => $name,
            'status'          => $targetStatus,
            'token'           => $token,
            'created_at'      => $createdAt,
            'confirmed_at'    => ($targetStatus === 'confirmed') ? $createdAt : null,
            'unsubscribed_at' => ($targetStatus === 'unsubscribed') ? date('Y-m-d H:i:s') : null,
            'source'          => 'csv_import',
        ];
        $imported++;
    }

    if ($imported > 0 || $updated > 0) {
        newsletter_save_subscribers($subs);
    }

    return [
        'ok'       => true,
        'imported' => $imported,
        'updated'  => $updated,
        'skipped'  => $skipped,
        'invalid'  => $invalid,
        'total'    => count($rowsToProcess)
    ];
}

/**
 * Responsive HTML shell for emails
 */
function newsletter_email_shell(string $title, string $innerHtml, string $unsubUrl = ''): string {
    $cfg = cms_config();
    $siteTitle = htmlspecialchars($cfg['site_title'] ?? 'KutBlog');
    $siteUrl = htmlspecialchars(base_url());
    $unsubBlock = $unsubUrl ? "
      <p style=\"margin-top:24px; font-size:12px; color:#71717a; text-align:center; line-height:1.5;\">
        Recibiste este correo porque estás suscrito a <strong>{$siteTitle}</strong>.<br>
        Si ya no deseas recibir nuestros boletines, puedes <a href=\"{$unsubUrl}\" style=\"color:#a1a1aa; text-decoration:underline;\">cancelar tu suscripción</a> en cualquier momento.
      </p>" : '';

    return <<<HTML
<!DOCTYPE html>
<html lang="es">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{$title}</title>
</head>
<body style="margin:0; padding:0; background-color:#09090b; font-family:-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif; color:#f4f4f5;">
  <table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0" style="background-color:#09090b; width:100%; padding:32px 16px;">
    <tr>
      <td align="center">
        <table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0" style="max-width:620px; background-color:#18181b; border:1px solid #27272a; border-radius:12px; overflow:hidden; box-shadow:0 10px 25px rgba(0,0,0,0.4);">
          <!-- Header -->
          <tr>
            <td style="padding:24px 32px; border-bottom:1px solid #27272a; text-align:left;">
              <a href="{$siteUrl}" style="text-decoration:none; font-size:20px; font-weight:700; color:#fafafa; letter-spacing:-0.02em;">
                {$siteTitle}
              </a>
            </td>
          </tr>
          <!-- Body -->
          <tr>
            <td style="padding:32px 32px 40px 32px; text-align:left; font-size:16px; line-height:1.75; color:#d4d4d8;">
              {$innerHtml}
            </td>
          </tr>
        </table>
        {$unsubBlock}
      </td>
    </tr>
  </table>
</body>
</html>
HTML;
}

/**
 * Format post HTML content for email clients
 * - Converts relative URLs to absolute URLs
 * - Embeds email-safe YouTube preview cards instead of iframes (which are blocked in email clients)
 * - Embeds email-safe audio cards with direct listen/download links
 * - Inlines clean styling for headings, paragraphs, lists, blockquotes, code, tables, images
 */
function newsletter_format_content_for_email(string $html, string $base, string $postUrl): string {
    if (trim($html) === '') return '';

    // 1. Convert relative URLs to absolute in src and href attributes (skip protocol-relative //)
    $html = preg_replace_callback(
        '/\b(src|href)=["\'](\/(?!\/)[^"\']*)["\']/i',
        function ($m) use ($base) {
            $rel = html_entity_decode($m[2], ENT_QUOTES, 'UTF-8');
            return $m[1] . '="' . htmlspecialchars($base . $rel, ENT_QUOTES, 'UTF-8') . '"';
        },
        $html
    );

    // Also relative paths like src="media/...", src="uploads/...", src="api/..." without leading slash
    $html = preg_replace_callback(
        '/\bsrc=["\']((?:media|uploads|api)\/[^"\']*)["\']/i',
        function ($m) use ($base) {
            $rel = html_entity_decode($m[1], ENT_QUOTES, 'UTF-8');
            return 'src="' . htmlspecialchars($base . '/' . $rel, ENT_QUOTES, 'UTF-8') . '"';
        },
        $html
    );

    // 1b. Make KutBlog galleries email-safe (remove JS carousel buttons/dots, inline figure styles)
    $html = preg_replace('/<div\b[^>]*class=["\'][^"\']*kutblog-carousel-dots[^"\']*["\'][^>]*>.*?<\/div>/is', '', $html);
    $html = preg_replace('/<button\b[^>]*class=["\'][^"\']*kutblog-carousel-(?:btn|dot)[^"\']*["\'][^>]*>.*?<\/button>/is', '', $html);
    $html = preg_replace('/<div\b[^>]*class=["\'][^"\']*kutblog-gallery(?:\s+[^"\']*)?["\'][^>]*>/i', '<div style="margin:20px 0;">', $html);
    $html = preg_replace('/<figure\b(?![^>]*style=)[^>]*class=["\'][^"\']*kutblog-gallery-item[^"\']*["\'][^>]*>/i', '<figure style="margin:0 0 18px 0; padding:0; text-align:center;">', $html);
    $html = preg_replace('/<figcaption\b(?![^>]*style=)[^>]*>/i', '<figcaption style="font-size:13px; color:#a1a1aa; margin-top:6px; text-align:center;">', $html);

    // 2. Convert YouTube iframes into email-safe clickable video preview cards
    $html = preg_replace_callback(
        '/(?:<div[^>]*class=["\'][^"\']*yt-embed[^"\']*["\'][^>]*>\s*)?<iframe[^>]*src=["\'][^"\']*(?:youtube(?:-nocookie)?\.com\/embed\/|youtu\.be\/)([a-zA-Z0-9_-]{11})[^"\']*["\'][^>]*><\/iframe>(?:\s*<\/div>)?/i',
        function ($m) {
            $vid = $m[1];
            return '<div style="margin:24px 0; border:1px solid #27272a; border-radius:8px; overflow:hidden; background-color:#000000; text-align:center;">'
                . '<a href="https://www.youtube.com/watch?v=' . $vid . '" target="_blank" style="text-decoration:none; display:block;">'
                . '<img src="https://img.youtube.com/vi/' . $vid . '/hqdefault.jpg" alt="Ver video en YouTube" style="width:100%; max-width:580px; height:auto; display:block; margin:0 auto; border:none;">'
                . '<div style="padding:10px 16px; background-color:#18181b; color:#fafafa; font-size:13px; font-weight:600; text-align:center;">'
                . '▶ Ver video en YouTube ↗'
                . '</div></a></div>';
        },
        $html
    );

    // 3. Convert Vimeo iframes into email-safe clickable card
    $html = preg_replace_callback(
        '/(?:<div[^>]*class=["\'][^"\']*yt-embed[^"\']*["\'][^>]*>\s*)?<iframe[^>]*src=["\'][^"\']*player\.vimeo\.com\/video\/(\d+)[^"\']*["\'][^>]*><\/iframe>(?:\s*<\/div>)?/i',
        function ($m) {
            $vid = $m[1];
            return '<div style="margin:24px 0; padding:16px; border:1px solid #27272a; border-radius:8px; background-color:#18181b; text-align:center;">'
                . '<a href="https://vimeo.com/' . $vid . '" target="_blank" style="color:#818cf8; text-decoration:none; font-weight:600; font-size:14px;">'
                . '🎬 Reproducir video en Vimeo ↗'
                . '</a></div>';
        },
        $html
    );

    // 4. Convert <audio> player into email-safe podcast/audio banner
    $html = preg_replace_callback(
        '/(?:<div[^>]*class=["\'][^"\']*media-audio[^"\']*["\'][^>]*>\s*)?<audio[^>]*src=["\']([^"\']+)["\'][^>]*>.*?<\/audio>(?:\s*<\/div>)?/is',
        function ($m) {
            $src = $m[1];
            return '<div style="margin:22px 0; background-color:#27272a; border-left:4px solid #6366f1; border-radius:8px; padding:14px 18px; font-size:14px;">'
                . '<span style="font-size:18px; margin-right:8px; vertical-align:middle;">🎵</span>'
                . '<a href="' . htmlspecialchars($src) . '" target="_blank" style="color:#818cf8; text-decoration:none; font-weight:600;">'
                . 'Reproducir audio / Escuchar episodio ↗'
                . '</a></div>';
        },
        $html
    );

    // 5. Convert <video> tags into link box
    $html = preg_replace_callback(
        '/<video[^>]*src=["\']([^"\']+)["\'][^>]*>.*?<\/video>/is',
        function ($m) {
            $src = $m[1];
            return '<div style="margin:22px 0; background-color:#18181b; border:1px solid #27272a; border-radius:8px; padding:16px; text-align:center;">'
                . '<a href="' . htmlspecialchars($src) . '" target="_blank" style="color:#818cf8; text-decoration:none; font-weight:600; font-size:14px;">'
                . '🎬 Reproducir archivo de video en el navegador ↗'
                . '</a></div>';
        },
        $html
    );

    // 6. Style typography elements with inline CSS
    // Paragraphs
    $html = preg_replace('/<p\b(?![^>]*style=)[^>]*>/i', '<p style="margin:0 0 18px 0; font-size:16px; line-height:1.75; color:#d4d4d8;">', $html);

    // Headings
    $html = preg_replace('/<h2\b(?![^>]*style=)[^>]*>/i', '<h2 style="margin:34px 0 14px 0; font-size:22px; font-weight:700; color:#fafafa; line-height:1.3; letter-spacing:-0.02em;">', $html);
    $html = preg_replace('/<h3\b(?![^>]*style=)[^>]*>/i', '<h3 style="margin:26px 0 12px 0; font-size:18px; font-weight:600; color:#fafafa; line-height:1.35;">', $html);
    $html = preg_replace('/<h4\b(?![^>]*style=)[^>]*>/i', '<h4 style="margin:22px 0 10px 0; font-size:16px; font-weight:600; color:#fafafa; line-height:1.4;">', $html);

    // Callout notes & blockquotes
    $html = preg_replace('/<blockquote\b[^>]*class=["\'][^"\']*callout-note[^"\']*["\'][^>]*>/i', '<blockquote style="margin:22px 0; padding:14px 18px; border-left:4px solid #6366f1; background-color:rgba(99,102,241,0.1); border-radius:0 8px 8px 0; color:#f4f4f5; font-style:normal; font-size:15px; line-height:1.65;">', $html);
    $html = preg_replace('/<blockquote\b(?![^>]*style=)[^>]*>/i', '<blockquote style="margin:22px 0; padding:10px 0 10px 18px; border-left:3px solid #6366f1; color:#a1a1aa; font-style:italic; font-size:16px; line-height:1.65; background-color:#18181b; border-radius:0 6px 6px 0;">', $html);

    // Pre & Code
    $html = preg_replace('/<pre\b(?![^>]*style=)[^>]*>/i', '<pre style="background-color:#18181b; border:1px solid #27272a; border-radius:8px; padding:14px 18px; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:13px; color:#e4e4e7; overflow-x:auto; line-height:1.55; margin:22px 0;">', $html);
    $html = preg_replace('/<code\b(?![^>]*style=)[^>]*>/i', '<code style="font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:0.9em; background-color:#27272a; color:#a5b4fc; padding:2px 5px; border-radius:4px;">', $html);

    // Lists
    $html = preg_replace('/<ul\b(?![^>]*style=)[^>]*>/i', '<ul style="margin:0 0 18px 0; padding-left:24px; color:#d4d4d8; line-height:1.75;">', $html);
    $html = preg_replace('/<ol\b(?![^>]*style=)[^>]*>/i', '<ol style="margin:0 0 18px 0; padding-left:24px; color:#d4d4d8; line-height:1.75;">', $html);
    $html = preg_replace('/<li\b(?![^>]*style=)[^>]*>/i', '<li style="margin-bottom:6px;">', $html);

    // Links (that don't already have a style attribute)
    $html = preg_replace('/<a\b(?![^>]*style=)([^>]*)>/i', '<a style="color:#818cf8; text-decoration:underline; text-underline-offset:3px;"$1>', $html);

    // Images (strip lazy-loading and ensure max-width & responsive height even when style already exists)
    $html = preg_replace_callback('/<img\b([^>]*)>/i', function ($m) {
        $attrs = preg_replace('/\s+(?:loading|decoding)=["\'][^"\']*["\']/i', '', $m[1]);
        if (preg_match('/\bstyle=(["\'])([^"\']*)\1/i', $attrs)) {
            $attrs = preg_replace_callback('/\bstyle=(["\'])([^"\']*)\1/i', function ($sm) {
                $val = trim($sm[2]);
                if ($val !== '' && !str_ends_with($val, ';')) $val .= ';';
                $lower = strtolower($val);
                if (!str_contains($lower, 'max-width')) $val .= 'max-width:100% !important;';
                if (!str_contains($lower, 'height')) $val .= 'height:auto !important;';
                return 'style=' . $sm[1] . $val . $sm[1];
            }, $attrs, 1);
        } else {
            $attrs .= ' style="max-width:100% !important; height:auto !important; border-radius:8px; margin:22px 0; display:block;"';
        }
        return '<img' . $attrs . '>';
    }, $html);

    // Horizontal Rule
    $html = preg_replace('/<hr\b(?![^>]*style=)[^>]*>/i', '<hr style="border:none; border-top:1px solid #27272a; margin:32px 0;">', $html);

    // Tables
    $html = preg_replace('/<table\b(?![^>]*style=)[^>]*>/i', '<table style="width:100%; border-collapse:collapse; margin:24px 0; font-size:14px; border:1px solid #27272a;">', $html);
    $html = preg_replace('/<th\b(?![^>]*style=)[^>]*>/i', '<th style="padding:8px 12px; background-color:#27272a; color:#fafafa; border:1px solid #3f3f46; text-align:left;">', $html);
    $html = preg_replace('/<td\b(?![^>]*style=)[^>]*>/i', '<td style="padding:8px 12px; border:1px solid #27272a; color:#d4d4d8;">', $html);

    return $html;
}

/**
 * Confirmation Email Template
 */
function newsletter_render_confirm_email(string $email, string $confirmUrl): string {
    $cfg = cms_config();
    $siteTitle = htmlspecialchars($cfg['site_title'] ?? 'KutBlog');
    $inner = <<<HTML
      <h2 style="margin:0 0 16px 0; font-size:22px; font-weight:700; color:#fafafa; letter-spacing:-0.02em;">Confirma tu suscripción</h2>
      <p style="margin:0 0 20px 0;">¡Hola! Gracias por tu interés en seguir las publicaciones de <strong>{$siteTitle}</strong>.</p>
      <p style="margin:0 0 28px 0;">Para completar el proceso y asegurarnos de que esta dirección de correo te pertenece, por favor haz clic en el siguiente botón:</p>
      <div style="text-align:center; margin:32px 0;">
        <a href="{$confirmUrl}" style="display:inline-block; background-color:#6366f1; color:#ffffff; font-size:15px; font-weight:600; text-decoration:none; padding:12px 28px; border-radius:8px; box-shadow:0 2px 8px rgba(99,102,241,0.3);">
          Confirmar suscripción
        </a>
      </div>
      <p style="margin:24px 0 0 0; font-size:13px; color:#71717a;">
        Si el botón no funciona, copia y pega este enlace en tu navegador:<br>
        <a href="{$confirmUrl}" style="color:#818cf8; word-break:break-all;">{$confirmUrl}</a>
      </p>
      <p style="margin:16px 0 0 0; font-size:12px; color:#71717a;">
        Si tú no solicitaste esta suscripción, puedes ignorar este mensaje tranquilamente.
      </p>
HTML;
    return newsletter_email_shell('Confirma tu suscripción', $inner);
}

/**
 * Broadcast Article Email Template
 */
function newsletter_render_broadcast_email(array $post, string $token): string {
    $base = rtrim(base_url(), '/');
    $postUrl = $base . '/article/' . rawurlencode($post['slug']);
    $unsubUrl = $base . '/api/subscribe.php?unsubscribe=' . urlencode($token);
    $title = htmlspecialchars($post['title'] ?? 'Nuevo artículo');
    $excerpt = htmlspecialchars($post['excerpt'] ?? '');
    
    // Cover / Featured Image
    $coverHtml = '';
    if (!empty($post['featured_image'])) {
        $cover = $post['featured_image'];
        if (str_starts_with($cover, '/')) $cover = $base . $cover;
        elseif (!str_starts_with($cover, 'http://') && !str_starts_with($cover, 'https://')) $cover = $base . '/' . $cover;
        $coverHtml = '<div style="margin:0 0 24px 0; border-radius:8px; overflow:hidden;"><a href="' . $postUrl . '"><img src="' . htmlspecialchars($cover) . '" alt="' . $title . '" style="width:100%; height:auto; display:block; border-radius:8px;"></a></div>';
    }

    // Date & Reading time metadata
    $dateStr = format_date($post['created_at'] ?? 'now', 'medium');
    $author = htmlspecialchars($post['author'] ?? ($post['user'] ?? ''));
    $words = str_word_count(strip_tags($post['content'] ?? ''));
    $readingMin = max(1, (int)ceil($words / 220));
    $metaParts = [];
    if ($author) $metaParts[] = "Por {$author}";
    $metaParts[] = $dateStr;
    $metaParts[] = "{$readingMin} min de lectura";
    $metaLine = implode(' · ', $metaParts);

    // Format full article content for email
    $rawContent = $post['content'] ?? '';
    if (($post['format'] ?? '') === 'markdown' && function_exists('flux_markdown')) {
        $rawContent = flux_markdown($rawContent);
    }
    $formattedBody = newsletter_format_content_for_email($rawContent, $base, $postUrl);

    // Optional lead / excerpt
    $excerptHtml = '';
    if ($excerpt !== '') {
        $excerptHtml = '<p style="margin:0 0 24px 0; font-size:17px; color:#a1a1aa; line-height:1.65; font-style:italic; border-bottom:1px solid #27272a; padding-bottom:18px;">' . $excerpt . '</p>';
    }

    $inner = <<<HTML
      {$coverHtml}
      <h1 style="margin:0 0 14px 0; font-size:26px; font-weight:700; color:#fafafa; line-height:1.25; letter-spacing:-0.02em;">
        <a href="{$postUrl}" style="color:#fafafa; text-decoration:none;">{$title}</a>
      </h1>
      <div style="font-size:13px; color:#71717a; margin-bottom:20px; font-family:-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;">
        {$metaLine}
      </div>
      {$excerptHtml}
      <div class="article-body" style="font-size:16px; line-height:1.75; color:#d4d4d8;">
        {$formattedBody}
      </div>
      <div style="margin:36px 0 10px 0; padding-top:24px; border-top:1px solid #27272a; text-align:center;">
        <a href="{$postUrl}" style="display:inline-block; background-color:#6366f1; color:#ffffff; font-size:14px; font-weight:600; text-decoration:none; padding:12px 26px; border-radius:8px; box-shadow:0 2px 8px rgba(99,102,241,0.3);">
          Ver o comentar en el blog ↗
        </a>
      </div>
HTML;
    return newsletter_email_shell($post['title'] ?? 'Nuevo artículo', $inner, $unsubUrl);
}

/**
 * Broadcast post to all confirmed subscribers
 */
function newsletter_broadcast_post(array $post, bool $force = false): array {
    if (empty($post['slug'])) return ['ok' => false, 'sent' => 0, 'error' => 'Artículo inválido'];
    if (!$force && !empty($post['newsletter_sent_at'])) {
        return ['ok' => true, 'sent' => 0, 'message' => 'Este artículo ya fue enviado previamente a los suscriptores.'];
    }

    $subs = newsletter_get_subscribers();
    $confirmed = array_filter($subs, fn($s) => ($s['status'] ?? '') === 'confirmed');

    if (empty($confirmed)) {
        return ['ok' => true, 'sent' => 0, 'message' => 'No hay suscriptores confirmados en la lista.'];
    }

    $sentCount = 0;
    $errors = [];
    $logFile = newsletter_dir() . '/sends.jsonl';

    foreach ($confirmed as $sub) {
        $email = $sub['email'];
        $token = $sub['token'] ?? '';
        $subject = '📰 ' . ($post['title'] ?? 'Nuevo artículo');
        $html = newsletter_render_broadcast_email($post, $token);
        $unsubUrl = rtrim(base_url(), '/') . '/api/subscribe.php?unsubscribe=' . urlencode($token);

        $res = newsletter_send_mail($email, $subject, $html, [
            'List-Unsubscribe' => "<{$unsubUrl}>"
        ]);

        $logEntry = [
            'ts'      => time(),
            'email'   => $email,
            'slug'    => $post['slug'],
            'success' => $res['ok'],
            'error'   => $res['error'] ?? ''
        ];
        @file_put_contents($logFile, json_encode($logEntry) . "\n", FILE_APPEND | LOCK_EX);

        if ($res['ok']) {
            $sentCount++;
        } else {
            $errors[] = $email . ': ' . ($res['error'] ?? 'Error desconocido');
        }
    }

    // Update post with sent timestamp
    require_once ROOT_PATH . '/core/content.php';
    $post['newsletter_sent_at'] = date('Y-m-d H:i:s');
    save_content('articles', $post);

    return [
        'ok'     => true,
        'sent'   => $sentCount,
        'total'  => count($confirmed),
        'errors' => $errors
    ];
}

/**
 * Render responsive newsletter subscription box widget for frontend
 */
function newsletter_render_box(): string {
    $base = rtrim(base_url(), '/');
    $sec = newsletter_security_config();
    $challenge = newsletter_create_challenge();
    $tokenAttr = htmlspecialchars($challenge['token'], ENT_QUOTES, 'UTF-8');
    $questionHtml = htmlspecialchars($challenge['question'], ENT_QUOTES, 'UTF-8');
    $difficulty = (int)($challenge['difficulty'] ?? 4);
    $turnstileEnabled = !empty($sec['turnstile_enabled']) && !empty($sec['turnstile_site_key']);
    $turnstileSiteKey = htmlspecialchars((string)($sec['turnstile_site_key'] ?? ''), ENT_QUOTES, 'UTF-8');
    $turnstileHtml = '';
    if ($turnstileEnabled) {
        $turnstileHtml = '
        <div class="cf-turnstile" data-sitekey="' . $turnstileSiteKey . '" data-theme="dark" style="margin:0.25rem auto 0 auto;"></div>
        <script src="https://challenges.cloudflare.com/turnstile/v0/api.js" async defer></script>';
    }
    return '
    <div class="kutblog-newsletter-widget" style="margin:2.5rem 0 1.5rem 0; padding:1.75rem; background:rgba(255,255,255,0.03); border:1px solid rgba(255,255,255,0.1); border-radius:12px; text-align:center;">
      <div style="font-size:1.75rem; margin-bottom:0.35rem;">📬</div>
      <h3 style="margin:0 0 0.4rem 0; font-size:1.15rem; font-weight:700;">Suscríbete al Boletín</h3>
      <p style="margin:0 auto 1.25rem auto; font-size:0.875rem; color:var(--muted, #a1a1aa); max-width:440px; line-height:1.5;">
        Recibe nuestras nuevas publicaciones directamente en tu correo. Cero spam, baja con un clic cuando quieras.
      </p>
      <form style="display:flex; flex-direction:column; max-width:420px; margin:0 auto; gap:0.65rem;" onsubmit="handleKutBlogNewsletter(event, this)">
        <div style="position:absolute; left:-9999px; width:1px; height:1px; overflow:hidden; opacity:0; pointer-events:none;" aria-hidden="true">
          <input type="text" name="website" tabindex="-1" autocomplete="off">
        </div>
        <input type="hidden" name="nl_token" value="' . $tokenAttr . '">
        <input type="hidden" name="nl_diff" value="' . $difficulty . '">
        <div style="display:flex; gap:0.5rem;">
          <input type="email" name="email" placeholder="tu-correo@ejemplo.com" required
                 style="flex:1; min-width:0; padding:0.6rem 0.85rem; border-radius:8px; border:1px solid var(--border, #3f3f46); background:rgba(0,0,0,0.2); color:var(--text, #fff); font-size:0.875rem;">
          <button type="submit" style="padding:0.6rem 1.1rem; border-radius:8px; border:none; background:var(--accent, #6366f1); color:#fff; font-weight:600; font-size:0.875rem; cursor:pointer; white-space:nowrap;">
            Suscribirme
          </button>
        </div>
        <div style="display:flex; align-items:center; justify-content:center; gap:0.5rem; font-size:0.8rem; color:var(--muted, #a1a1aa);">
          <label style="margin:0;">Verificación antibot: ¿Cuánto es <strong class="nl-captcha-q">' . $questionHtml . '</strong>?</label>
          <input type="number" name="nl_answer" inputmode="numeric" required placeholder="?"
                 style="width:68px; padding:0.35rem 0.5rem; border-radius:6px; border:1px solid var(--border, #3f3f46); background:rgba(0,0,0,0.2); color:var(--text, #fff); font-size:0.85rem; text-align:center;">
        </div>' . $turnstileHtml . '
      </form>
      <div class="nl-widget-msg" style="display:none; margin-top:0.85rem; font-size:0.85rem; font-weight:500;"></div>
      <script>
      async function solveKutBlogPow(payload, diff) {
        if (!diff || diff <= 0 || !window.crypto || !window.crypto.subtle) return "";
        var target = "0".repeat(diff);
        var enc = new TextEncoder();
        for (var i = 0; i < 600000; i++) {
          var nonce = i.toString(36);
          var buf = await crypto.subtle.digest("SHA-256", enc.encode(payload + ":" + nonce));
          var arr = new Uint8Array(buf);
          var hex = "";
          for (var j = 0; j < Math.ceil(diff / 2); j++) {
            hex += arr[j].toString(16).padStart(2, "0");
          }
          if (hex.startsWith(target)) return nonce;
        }
        return "";
      }
      function refreshKutBlogNewsletterChallenge(form) {
        fetch("' . $base . '/api/subscribe.php?challenge=1", {cache: "no-store"})
          .then(function(r){ return r.json(); })
          .then(function(c){
            if (c && c.ok) {
              var tok = form.querySelector("input[name=nl_token]");
              var dif = form.querySelector("input[name=nl_diff]");
              var q = form.querySelector(".nl-captcha-q");
              var ans = form.querySelector("input[name=nl_answer]");
              if (tok) tok.value = c.token;
              if (dif) dif.value = String(c.difficulty || 0);
              if (q) q.textContent = c.question;
              if (ans) ans.value = "";
            }
          }).catch(function(){});
        if (window.turnstile) {
          try { window.turnstile.reset(); } catch(e) {}
        }
      }
      async function handleKutBlogNewsletter(e, form) {
        e.preventDefault();
        var btn = form.querySelector("button[type=submit]");
        var msg = form.parentNode.querySelector(".nl-widget-msg");
        var email = form.querySelector("input[name=email]").value;
        var hp = form.querySelector("input[name=website]").value;
        var token = form.querySelector("input[name=nl_token]").value;
        var diff = parseInt((form.querySelector("input[name=nl_diff]") || {}).value || "0", 10);
        var answer = form.querySelector("input[name=nl_answer]").value;
        var tsEl = form.querySelector("input[name=cf-turnstile-response]");
        var tsResp = tsEl ? tsEl.value : "";
        btn.disabled = true;
        btn.textContent = "Verificando...";
        try {
          var payload = token.split(".")[0] || "";
          var powNonce = await solveKutBlogPow(payload, diff);
          var r = await fetch("' . $base . '/api/subscribe.php", {
            method: "POST",
            headers: {"Content-Type": "application/json"},
            body: JSON.stringify({
              email: email,
              website: hp,
              nl_token: token,
              nl_answer: answer,
              nl_pow: powNonce,
              "cf-turnstile-response": tsResp
            })
          });
          var d = await r.json();
          msg.style.display = "block";
          if (d.ok) {
            msg.style.color = "#10b981";
            msg.textContent = d.message || "✓ Te hemos enviado un correo de confirmación.";
            form.reset();
          } else {
            msg.style.color = "#ef4444";
            msg.textContent = d.error || "Ocurrió un error. Inténtalo de nuevo.";
          }
          refreshKutBlogNewsletterChallenge(form);
        } catch (err) {
          msg.style.display = "block";
          msg.style.color = "#ef4444";
          msg.textContent = "Error al conectar con el servidor.";
        }
        btn.disabled = false;
        btn.textContent = "Suscribirme";
      }
      </script>
    </div>';
}
