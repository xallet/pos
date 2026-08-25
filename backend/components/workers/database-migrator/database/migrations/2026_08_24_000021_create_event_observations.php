<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'event_observations', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('event_id');
            $table->text('content_id')->default('');
            $table->text('binding_id')->default('');
            $table->text('node_id')->default('');
            $table->text('adapter_id')->default('');
            $table->text('provider_event_id')->default('');
            $table->text('payload_cid')->default('');
            $table->text('body')->default('{}');
            $table->text('observed_at');
            $table->unique(['event_id', 'binding_id', 'node_id']);
        });
        xallet_add_column($schema, 'event_observations', 'content_id', static function (Blueprint $table): void {
            $table->text('content_id')->default('');
        });
        xallet_add_column($schema, 'event_observations', 'adapter_id', static function (Blueprint $table): void {
            $table->text('adapter_id')->default('');
        });
        xallet_add_column($schema, 'event_observations', 'provider_event_id', static function (Blueprint $table): void {
            $table->text('provider_event_id')->default('');
        });
        xallet_add_column($schema, 'event_observations', 'payload_cid', static function (Blueprint $table): void {
            $table->text('payload_cid')->default('');
        });
        xallet_add_column($schema, 'event_observations', 'body', static function (Blueprint $table): void {
            $table->text('body')->default('{}');
        });
        $connection = $this->getConnection();
        $connection->statement("UPDATE event_observations SET content_id=event_id WHERE content_id=''");
        $connection->statement('DROP INDEX IF EXISTS idx_observation_provider_alias');
        $connection->statement("CREATE INDEX IF NOT EXISTS idx_observation_provider_alias_lookup ON event_observations(binding_id,adapter_id,provider_event_id) WHERE provider_event_id<>''");
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'event_observations');
    }
};
