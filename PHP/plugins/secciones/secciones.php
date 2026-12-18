<?php
defined('ROOT_PATH') || exit;

function sec_storage_file(): string {
    return CONTENT_PATH . '/sections.json';
}

function sec_list(): array {
    $file = sec_storage_file();
    if (!is_file($file)) return [];
    $data = json_decode((string)@file_get_contents($file), true);
    return is_array($data) ? $data : [];
}

function sec_save_all(array $sections): bool {
    $dir = dirname(sec_storage_file());
    if (!is_dir($dir)) @mkdir($dir, 0755, true);
    $json = json_encode(array_values($sections), JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    return $json !== false && @file_put_contents(sec_storage_file(), $json . "\n", LOCK_EX) !== false;
}

function sec_get(string $slug): ?array {
    foreach (sec_list() as $sec) {
        if (($sec['slug'] ?? '') === $slug) return $sec;
    }
    return null;
}

function sec_slugify(string $text): string {
    $text = mb_strtolower(trim($text), 'UTF-8');
    $map = ['á'=>'a','é'=>'e','í'=>'i','ó'=>'o','ú'=>'u','ü'=>'u','ñ'=>'n','ç'=>'c'];
    $text = strtr($text, $map);
    $text = preg_replace('/[^a-z0-9]+/', '-', $text);
    return trim((string)$text, '-');
}

function sec_get_articles(string $sectionSlug, int $page = 1, int $perPage = 10): array {
    $all = list_content('articles', true, 1, 9999);
    $items = array_values(array_filter($all['items'] ?? [], function ($p) use ($sectionSlug) {
        return ($p['section'] ?? '') === $sectionSlug;
    }));
    $total = count($items);
    $pages = max(1, (int)ceil($total / max(1, $perPage)));
    $offset = max(0, ($page - 1) * $perPage);
    return [
        'items' => array_slice($items, $offset, $perPage),
        'total' => $total,
        'pages' => $pages,
        'page'  => $page,
    ];
}

function sec_render_rss(array $section): void {
    $cfg = cms_config();
    $siteTitle = ($cfg['site_title'] ?? 'KutBlog') . ' · ' . ($section['name'] ?? '');
    $baseUrl = rtrim((string)base_url(), '/');
    $secUrl = $baseUrl . '/section/' . rawurlencode($section['slug']);
    $feedUrl = $secUrl . '/rss.xml';
    $limit = max(1, (int)($cfg['rss_posts_limit'] ?? 20));
    $res = sec_get_articles($section['slug'], 1, $limit);

    header('Content-Type: application/rss+xml; charset=utf-8');
    echo '<?xml version="1.0" encoding="UTF-8"?>' . "\n";
    ?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title><?= htmlspecialchars($siteTitle, ENT_XML1, 'UTF-8') ?></title>
    <link><?= htmlspecialchars($secUrl, ENT_XML1, 'UTF-8') ?></link>
    <description><?= htmlspecialchars((string)($section['description'] ?? $cfg['tagline'] ?? ''), ENT_XML1, 'UTF-8') ?></description>
    <language><?= htmlspecialchars(site_lang(), ENT_XML1, 'UTF-8') ?></language>
    <atom:link href="<?= htmlspecialchars($feedUrl, ENT_XML1, 'UTF-8') ?>" rel="self" type="application/rss+xml" />
    <?php foreach ($res['items'] as $item):
        $itemUrl = $baseUrl . '/article/' . rawurlencode($item['slug']);
        $pubDate = date(DATE_RSS, strtotime((string)($item['created_at'] ?? 'now')));
        $desc = !empty($item['excerpt']) ? $item['excerpt'] : mb_substr(strip_tags((string)($item['content'] ?? '')), 0, 280);
    ?>
    <item>
      <title><?= htmlspecialchars((string)($item['title'] ?? ''), ENT_XML1, 'UTF-8') ?></title>
      <link><?= htmlspecialchars($itemUrl, ENT_XML1, 'UTF-8') ?></link>
      <guid isPermaLink="true"><?= htmlspecialchars($itemUrl, ENT_XML1, 'UTF-8') ?></guid>
      <pubDate><?= $pubDate ?></pubDate>
      <description><?= htmlspecialchars($desc, ENT_XML1, 'UTF-8') ?></description>
    </item>
    <?php endforeach; ?>
  </channel>
</rss>
    <?php
}

function sec_route_request(string $path, array $segments): bool {
    if (($segments[0] ?? '') !== 'section') {
        return false;
    }
    $slug = $segments[1] ?? '';
    if ($slug === '') {
        return false;
    }
    $section = sec_get($slug);
    if (!$section) {
        http_response_code(404);
        render_theme('404', []);
        return true;
    }
    if (($segments[2] ?? '') === 'rss.xml') {
        sec_render_rss($section);
        return true;
    }
    $cfg = cms_config();
    $perPage = max(1, (int)($cfg['posts_per_page'] ?? 8));
    $pageNum = max(1, (int)($_GET['page'] ?? 1));
    $posts = sec_get_articles($slug, $pageNum, $perPage);
    render_theme('index', [
        'posts'    => $posts,
        'category' => $section['name'],
        'page_num' => $pageNum,
    ]);
    return true;
}
