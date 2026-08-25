<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'deliveries', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('event_id');
            $table->text('content_id')->default('');
            $table->text('route_id');
            $table->text('grant_id');
            $table->text('target_capability');
            $table->text('selected_node_id')->default('');
            $table->text('endpoint_id')->default('');
            $table->text('status');
            $table->binary('envelope');
            $table->text('idempotency_key')->unique();
            $table->integer('attempt_count')->default(0);
            $table->text('next_attempt_at')->nullable();
            $table->integer('last_status_code')->default(0);
            $table->text('last_error')->default('');
            $table->text('approved_at')->nullable();
            $table->text('rejected_at')->nullable();
            $table->text('delivered_at')->nullable();
            $table->text('created_at');
            $table->text('updated_at');
        });
        xallet_add_column($schema, 'deliveries', 'content_id', static function (Blueprint $table): void {
            $table->text('content_id')->default('');
        });
        $connection = $this->getConnection();
        $connection->statement('CREATE INDEX IF NOT EXISTS idx_deliveries_work ON deliveries(status,next_attempt_at)');
        $connection->statement("UPDATE deliveries SET content_id=event_id WHERE content_id=''");
        $connection->statement("UPDATE deliveries SET status='queued',last_error='recovered after runtime restart',next_attempt_at=NULL WHERE status='delivering'");
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'deliveries');
    }
};
