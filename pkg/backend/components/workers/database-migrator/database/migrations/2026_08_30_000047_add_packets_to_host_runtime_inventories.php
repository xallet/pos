<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        xallet_add_column($schema, 'host_runtime_inventories', 'packets', static function (Blueprint $table): void {
            $table->text('packets')->default('[]');
        });
    }

    public function down(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        if ($schema->hasColumn('host_runtime_inventories', 'packets')) {
            $schema->table('host_runtime_inventories', static function (Blueprint $table): void {
                $table->dropColumn('packets');
            });
        }
    }
};
