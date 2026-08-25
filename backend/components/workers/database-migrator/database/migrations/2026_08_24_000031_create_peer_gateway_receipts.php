<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'peer_gateway_receipts', static function (Blueprint $table): void {
            $table->text('signature_hash')->primary();
            $table->text('source_node_id');
            $table->text('route_lease_id');
            $table->text('expires_at');
            $table->text('accepted_at');
        });
        $this->getConnection()->statement('CREATE INDEX IF NOT EXISTS idx_peer_gateway_receipts_expiry ON peer_gateway_receipts(expires_at)');
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'peer_gateway_receipts');
    }
};
