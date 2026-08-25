<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'graph_control_events', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('body');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'graph_control_events');
    }
};
