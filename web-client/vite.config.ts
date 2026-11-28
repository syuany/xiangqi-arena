import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, type Plugin } from 'vite';
import vue from '@vitejs/plugin-vue';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const buildVersion = process.env.APP_BUILD_VERSION || String(Date.now());

function collectFilesRecursively(rootDir: string, currentDir = rootDir): string[] {
  if (!fs.existsSync(currentDir)) return [];
  const entries = fs.readdirSync(currentDir, { withFileTypes: true });
  const files: string[] = [];
  for (const entry of entries) {
    const fullPath = path.join(currentDir, entry.name);
    if (entry.isDirectory()) {
      files.push(...collectFilesRecursively(rootDir, fullPath));
    } else if (entry.isFile()) {
      files.push(path.relative(rootDir, fullPath).split(path.sep).join('/'));
    }
  }
  return files;
}

function computeAssetContentVersion(assetsDir: string): string {
  const relFiles = collectFilesRecursively(assetsDir).sort();
  if (relFiles.length === 0) return 'dev';
  const hash = crypto.createHash('sha256');
  for (const rel of relFiles) {
    hash.update(rel);
    hash.update('\0');
    hash.update(fs.readFileSync(path.join(assetsDir, rel)));
    hash.update('\0');
  }
  return hash.digest('hex').slice(0, 12);
}

const assetContentVersion =
  process.env.ASSET_CONTENT_VERSION ||
  computeAssetContentVersion(path.resolve(__dirname, 'public/assets'));

function emitVersionJsonPlugin(version: string): Plugin {
  const payload = JSON.stringify({ version }, null, 2);
  return {
    name: 'emit-version-json',
    generateBundle() {
      this.emitFile({
        type: 'asset',
        fileName: 'version.json',
        source: payload,
      });
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        if (req.url && req.url.split('?')[0] === '/version.json') {
          res.setHeader('Content-Type', 'application/json; charset=utf-8');
          res.setHeader('Cache-Control', 'no-cache, no-store, must-revalidate');
          res.end(payload);
          return;
        }
        next();
      });
    },
  };
}

export default defineConfig({
  define: {
    __APP_BUILD_VERSION__: JSON.stringify(buildVersion),
    __ASSET_CONTENT_VERSION__: JSON.stringify(assetContentVersion),
  },
  plugins: [vue(), emitVersionJsonPlugin(buildVersion)],
  server: {
    port: 5173,
    proxy: {
      '/ws': {
        target: 'ws://127.0.0.1:8080',
        ws: true,
      },
      '/api': {
        target: 'http://127.0.0.1:8080',
      },
    },
  },
});
