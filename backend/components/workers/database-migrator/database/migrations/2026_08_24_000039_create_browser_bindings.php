<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'browser_bindings', static function (Blueprint $table): void {
            $table->text('pocket_id');
            $table->text('item_id');
            $table->text('computer_node_id');
            $table->text('manager_id');
            $table->text('context_id');
            $table->text('link_node_id');
            $table->text('capabilities')->default('[]');
            $table->text('status');
            $table->text('created_at');
            $table->text('updated_at');
            $table->text('approved_at')->nullable();
            $table->text('rejected_at')->nullable();
            $table->text('released_at')->nullable();
            $table->primary(['pocket_id', 'item_id']);
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'browser_bindings');
    }
};
