#!/usr/bin/env php
<?php

declare(strict_types=1);

use Illuminate\Database\Capsule\Manager as Capsule;
use Illuminate\Database\Migrations\DatabaseMigrationRepository;
use Illuminate\Database\Migrations\Migrator;
use Illuminate\Events\Dispatcher;
use Illuminate\Filesystem\Filesystem;

function respond(bool $ok, array $extra = []): never
{
    echo json_encode(
        array_merge([
            'protocol' => 'xallet.database.v1',
            'ok' => $ok,
        ], $extra),
        JSON_UNESCAPED_SLASHES
    ) . PHP_EOL;
    exit($ok ? 0 : 1);
}

try {
    $autoloadCandidates = array_filter([
        getenv('XALLET_MIGRATOR_AUTOLOAD') ?: null,
        __DIR__ . '/../vendor/autoload.php',
    ]);
    foreach ($autoloadCandidates as $autoload) {
        if (is_file($autoload)) {
            require_once $autoload;
            break;
        }
    }
    if (!class_exists(Capsule::class)) {
        throw new RuntimeException('Illuminate Database is not installed; run composer install for the database-migrator Worker');
    }

    $line = fgets(STDIN);
    if ($line === false || trim($line) === '') {
        throw new InvalidArgumentException('database migration request is empty');
    }
    $request = json_decode($line, true, 512, JSON_THROW_ON_ERROR);
    if (($request['protocol'] ?? '') !== 'xallet.database.v1') {
        throw new InvalidArgumentException('unsupported database migration protocol');
    }
    if (($request['operation'] ?? '') !== 'migrate') {
        throw new InvalidArgumentException('unsupported database migration operation');
    }

    $database = trim((string) ($request['database'] ?? ''));
    if ($database === '') {
        throw new InvalidArgumentException('database path is empty');
    }
    $migrationsPath = trim((string) ($request['migrations_path'] ?? ''));
    if ($migrationsPath === '' || !is_dir($migrationsPath)) {
        $migrationsPath = __DIR__ . '/../database/migrations';
    }
    if (!is_dir($migrationsPath)) {
        throw new RuntimeException("migration directory does not exist: {$migrationsPath}");
    }

    $parent = dirname($database);
    if (!is_dir($parent) && !mkdir($parent, 0755, true) && !is_dir($parent)) {
        throw new RuntimeException("unable to create database directory: {$parent}");
    }
    if (!is_file($database) && !touch($database)) {
        throw new RuntimeException("unable to create SQLite database: {$database}");
    }

    $capsule = new Capsule();
    $capsule->addConnection([
        'driver' => 'sqlite',
        'database' => $database,
        'prefix' => '',
        'foreign_key_constraints' => true,
    ]);
    $capsule->setAsGlobal();
    $capsule->bootEloquent();

    $connection = $capsule->getConnection();
    $connection->statement('PRAGMA busy_timeout = 5000');
    $connection->statement('PRAGMA journal_mode = WAL');
    $connection->statement('PRAGMA foreign_keys = ON');

    $repository = new DatabaseMigrationRepository($capsule->getDatabaseManager(), 'migrations');
    $repository->setSource('default');
    if (!$repository->repositoryExists()) {
        $repository->createRepository();
    }
    $before = $repository->getRan();

    $migrator = new Migrator(
        $repository,
        $capsule->getDatabaseManager(),
        new Filesystem(),
        new Dispatcher()
    );
    $migrator->run([$migrationsPath]);

    $applied = array_values(array_diff($repository->getRan(), $before));

    respond(true, [
        'applied' => $applied,
        'message' => $applied === [] ? 'database is up to date' : 'database migrated',
    ]);
} catch (Throwable $error) {
    fwrite(STDERR, $error->getMessage() . PHP_EOL);
    respond(false, ['error' => $error->getMessage()]);
}
