<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'channel_events', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('account_link_id')->default('');
            $table->text('provider_event_id')->default('');
            $table->text('logical_key')->default('');
            $table->text('body');
            $table->text('received_at');
        });
        xallet_add_column($schema, 'channel_events', 'account_link_id', static function (Blueprint $table): void {
            $table->text('account_link_id')->default('');
        });
        xallet_add_column($schema, 'channel_events', 'provider_event_id', static function (Blueprint $table): void {
            $table->text('provider_event_id')->default('');
        });
        xallet_add_column($schema, 'channel_events', 'logical_key', static function (Blueprint $table): void {
            $table->text('logical_key')->default('');
        });
        $connection = $this->getConnection();
        $connection->statement("UPDATE channel_events SET logical_key=id WHERE logical_key=''");
        $connection->statement('CREATE UNIQUE INDEX IF NOT EXISTS idx_channel_events_logical_key ON channel_events(logical_key)');
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'channel_events');
    }
};
