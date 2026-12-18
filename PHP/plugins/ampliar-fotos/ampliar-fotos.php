<?php
defined('ROOT_PATH') || exit;

function ampliar_fotos_assets(string $html): string {
    $end = stripos($html, '</head>');
    if ($end === false || stripos($html, '<img') === false) return $html;
    $base = htmlspecialchars(rtrim(base_url(), '/') . '/plugins/ampliar-fotos/', ENT_QUOTES, 'UTF-8');
    return substr_replace($html, '<link rel="stylesheet" href="' . $base . 'visor.css">'
        . '<script defer src="' . $base . 'visor.js"></script>', $end, 0);
}

if (function_exists('cms_add_hook')) {
    cms_add_hook('theme_rendered_html', static function (string $html, string $template): string {
        return $template === 'single' ? ampliar_fotos_assets($html) : $html;
    });
} elseif (PHP_SAPI !== 'cli' && realpath($_SERVER['SCRIPT_FILENAME'] ?? '') === realpath(ROOT_PATH . '/index.php')
    && in_array($_SERVER['REQUEST_METHOD'] ?? '', ['GET', 'HEAD'], true)) {
    // La edición oficial 2.3.63 carga plugins antes de renderizar el tema.
    ob_start(static function (string $html): string {
        if (!preg_match('~^\s*(?:<!doctype html\b|<html\b)~i', $html)
            || !preg_match('~class=["\'][^"\']*\b(?:calendar-)?prose\b~i', $html)) return $html;
        return ampliar_fotos_assets($html);
    });
}
