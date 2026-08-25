<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'audit_entries', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id')->default('');
            $table->text('kind');
            $table->text('resource_id')->default('');
            $table->text('details')->default('{}');
            $table->text('occurred_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'audit_entries');
    }
};
