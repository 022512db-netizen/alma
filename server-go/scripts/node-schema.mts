// Migrates one database the way Node's DatabaseService.initialize() does
// (createTables + ensureGalleryCacheReady), without the memory/embedding
// services it starts in the background: the schema golden (G18b).
//   npx tsx server-go/scripts/node-schema.mts <db>
import { DatabaseService } from '../../electron/database-sqlite';

(DatabaseService.prototype as any).initializeMemoryAndEmbeddings = () => {};
const service = new DatabaseService();
(service as any).dbPath = process.argv[2];
await service.initialize();
(service as any).sqlite.close();
process.exit(0);
