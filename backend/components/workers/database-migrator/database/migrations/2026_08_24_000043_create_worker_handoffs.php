<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'worker_handoffs', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('request_id');
            $table->text('idempotency_key')->unique();
            $table->text('worker_id');
            $table->text('package_id');
            $table->text('source_node_id');
            $table->text('target_node_id');
            $table->text('pocket_id')->default('');
            $table->text('item_id')->default('');
            $table->text('approval_id')->default('');
            $table->text('mode');
            $table->text('stage');
            $table->text('target_load_id')->default('');
            $table->text('reason')->default('');
            $table->boolean('retryable')->default(false);
            $table->text('checkpoint')->default('');
            $table->text('created_at');
            $table->text('updated_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'worker_handoffs');
    }
};
