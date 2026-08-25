<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'load_replica_members', static function (Blueprint $table): void {
            $table->text('parent_load_id');
            $table->integer('ordinal');
            $table->text('load_id')->unique();
            $table->text('service_id');
            $table->text('updated_at');
            $table->primary(['parent_load_id', 'ordinal']);
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'load_replica_members');
    }
};
