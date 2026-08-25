<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'entity_ingresses', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('name');
            $table->text('hostname')->default('');
            $table->text('path_prefix');
            $table->text('target_capability');
            $table->text('tls_mode');
            $table->integer('enabled');
            $table->text('created_at');
            $table->text('updated_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'entity_ingresses');
    }
};
