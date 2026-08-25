<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'operations', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('kind');
            $table->text('subject');
            $table->text('status');
            $table->text('message')->default('');
            $table->text('result')->default('{}');
            $table->text('created_at');
            $table->text('updated_at');
            $table->text('completed_at')->nullable();
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'operations');
    }
};
