<?php

declare(strict_types=1);

$packageRoot = dirname(__DIR__);
$vendorRoot = $packageRoot . '/vendor';
$outputRoot = $packageRoot . '/build';
$output = $outputRoot . '/xallet-migrate.phar';

if (!is_file($vendorRoot . '/autoload.php')) {
    fwrite(STDERR, "Composer dependencies are missing; run composer install first.\n");
    exit(1);
}
if (!class_exists(Phar::class)) {
    fwrite(STDERR, "The Phar extension is required to package the migration Worker.\n");
    exit(1);
}

if (!is_dir($outputRoot) && !mkdir($outputRoot, 0755, true) && !is_dir($outputRoot)) {
    throw new RuntimeException("unable to create {$outputRoot}");
}
if (is_file($output)) {
    unlink($output);
}

$phar = new Phar($output);
$phar->startBuffering();
$phar->addFile($packageRoot . '/bin/xallet-migrate.php', 'bin/xallet-migrate.php');
$phar->addFile($packageRoot . '/database/migration_support.php', 'database/migration_support.php');
$phar->buildFromDirectory($vendorRoot, '/^.*\.php$/');
$phar->setStub($phar->createDefaultStub('bin/xallet-migrate.php'));
$phar->stopBuffering();

fwrite(STDOUT, "created {$output}\n");
