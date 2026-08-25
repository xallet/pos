<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'replication_peers', static function (Blueprint $table): void {
            $table->text('node_id')->primary();
            $table->integer('pull_cursor')->default(0);
            $table->integer('push_cursor')->default(0);
            $table->text('last_error')->default('');
            $table->text('last_sync_at')->nullable();
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'replication_peers');
    }
};
