<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'account_bindings', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('account_link_id');
            $table->text('node_id');
            $table->text('adapter_id')->default('');
            $table->text('provider_account_id')->default('');
            $table->text('session_ref')->default('');
            $table->text('capabilities');
            $table->text('status');
            $table->integer('priority')->default(0);
            $table->text('metadata')->default('{}');
            $table->text('last_seen');
            $table->text('created_at');
            $table->text('updated_at');
            $table->unique(['account_link_id', 'node_id', 'session_ref']);
        });
        xallet_add_column($schema, 'account_bindings', 'adapter_id', static function (Blueprint $table): void {
            $table->text('adapter_id')->default('');
        });
        xallet_add_column($schema, 'account_bindings', 'provider_account_id', static function (Blueprint $table): void {
            $table->text('provider_account_id')->default('');
        });
        $this->getConnection()->statement('CREATE INDEX IF NOT EXISTS idx_bindings_account ON account_bindings(account_link_id,status)');
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'account_bindings');
    }
};
