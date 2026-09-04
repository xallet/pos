<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        xallet_add_column($schema, 'entity_seeds', 'coordinator_binding', static function (Blueprint $table): void {
            $table->text('coordinator_binding')->default('{}');
        });
    }

    public function down(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        if ($schema->hasColumn('entity_seeds', 'coordinator_binding')) {
            $schema->table('entity_seeds', static function (Blueprint $table): void {
                $table->dropColumn('coordinator_binding');
            });
        }
    }
};
