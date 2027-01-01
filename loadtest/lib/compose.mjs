import { spawnSync } from 'node:child_process';
import { tmpdir } from 'node:os';

export const PROJECT = process.env.PROJECT || 'support-inbox-load';

// The project "support-inbox" holds the user's demo data.
if (PROJECT === 'support-inbox') {
  console.error('Từ chối chạy: project "support-inbox" chứa dữ liệu demo. Đặt PROJECT khác.');
  process.exit(1);
}

// Runs a command in a service of the running stack and returns its stdout.
export function exec(service, command, input = '') {
  const result = spawnSync('docker', ['compose', '-p', PROJECT, 'exec', '-T', service, ...command], {
    input,
    encoding: 'utf8',
    maxBuffer: 256 * 1024 * 1024,
    // Outside the repo, so compose reads neither compose.yaml nor the .env with the real API key.
    cwd: tmpdir(),
    env: { ...process.env, GEMINI_API_KEY: '', COMPOSE_PROFILES: '' },
  });
  if (result.status !== 0) {
    throw new Error(`Lệnh trong ${PROJECT}/${service} lỗi: ${result.error?.message ?? result.stderr.trim()}`);
  }
  return result.stdout;
}

export function psql(sql) {
  return exec('postgres', ['psql', '-U', 'support', '-d', 'support_inbox', '-qAt', '-F', '\t', '-v', 'ON_ERROR_STOP=1'], sql);
}

// mongosh reads a file, not stdin: piped input would run line by line like a REPL.
export function mongosh(script) {
  return exec('mongo', ['sh', '-c', 'f=$(mktemp) && cat > "$f.js" && mongosh --quiet support_inbox "$f.js"; s=$?; rm -f "$f" "$f.js"; exit $s'], script);
}
