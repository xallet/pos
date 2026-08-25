<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'node_endpoints', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('node_id');
            $table->text('capability');
            $table->text('url');
            $table->integer('enabled');
            $table->integer('last_status_code')->default(0);
            $table->text('last_error')->default('');
            $table->text('last_attempt_at')->nullable();
            $table->text('created_at');
            $table->text('updated_at');
            $table->unique(['node_id', 'capability', 'url']);
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'node_endpoints');
    }
};
