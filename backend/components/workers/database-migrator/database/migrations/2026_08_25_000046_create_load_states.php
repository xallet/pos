<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'load_states', static function (Blueprint $table): void {
            $table->text('load_id');
            $table->text('service_id');
            $table->text('builder_package_id')->default('');
            $table->text('desired_status');
            $table->text('status');
            $table->text('health_status');
            $table->text('updated_at');
            $table->primary('load_id');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'load_states');
    }
};
