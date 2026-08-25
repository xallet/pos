<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'remote_load_log_nonces', static function (Blueprint $table): void {
            $table->text('nonce')->primary();
            $table->text('source_node_id');
            $table->text('load_id');
            $table->text('created_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'remote_load_log_nonces');
    }
};
