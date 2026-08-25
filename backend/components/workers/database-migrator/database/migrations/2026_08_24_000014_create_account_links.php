<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'account_links', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('adapter_id');
            $table->text('provider');
            $table->text('provider_account_id');
            $table->text('label');
            $table->text('status');
            $table->text('metadata')->default('{}');
            $table->text('created_at');
            $table->text('updated_at');
            $table->unique(['entity_id', 'adapter_id', 'provider', 'provider_account_id']);
        });
        $this->getConnection()->statement('CREATE INDEX IF NOT EXISTS idx_accounts_lookup ON account_links(adapter_id,provider,provider_account_id,status)');
        $this->getConnection()->statement('CREATE UNIQUE INDEX IF NOT EXISTS idx_account_links_logical_identity ON account_links(entity_id,provider,provider_account_id)');
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'account_links');
    }
};
