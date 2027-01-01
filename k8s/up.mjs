// Builds the images, creates the local cluster if needed and deploys everything. Safe to run again:
// it is also how a change is deployed. Every command is printed, so each can be run by hand.
//
//   node k8s/up.mjs                 build, load and deploy
//   node k8s/up.mjs image v2        only build the backend as v2 and load it, to practise a rollout
//
// Remove everything, including the data: kind delete cluster --name support-inbox
import { spawnSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { homedir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const CLUSTER = 'support-inbox';
const ROOT = dirname(dirname(fileURLToPath(import.meta.url)));
// Always explicit, so this script cannot deploy to another cluster that kubectl points at.
const CONTEXT = ['--context', `kind-${CLUSTER}`];
const kind = findKind();

function findKind() {
  if (process.env.KIND) return process.env.KIND;
  const local = join(homedir(), 'bin', process.platform === 'win32' ? 'kind.exe' : 'kind');
  return existsSync(local) ? local : 'kind';
}

function exec(command, args, options) {
  const result = spawnSync(command, args, { cwd: ROOT, encoding: 'utf8', ...options });
  if (result.error) {
    console.error(`Không chạy được ${command}: ${result.error.message}`);
    process.exit(1);
  }
  return result;
}

function run(command, ...args) {
  console.log(`\n> ${command} ${args.join(' ')}`);
  return exec(command, args, { stdio: 'inherit' }).status === 0;
}

function must(command, ...args) {
  if (!run(command, ...args)) {
    console.error(`\nDừng lại: lệnh trên bị lỗi.`);
    process.exit(1);
  }
}

const kubectl = (...args) => must('kubectl', ...CONTEXT, ...args);

// The names differ from compose on purpose: building here must not change the demo's images.
function build(name, context, tag = 'v1') {
  const image = `support-inbox-k8s-${name}:${tag}`;
  must('docker', 'build', '--tag', image, context);
  return image;
}

const load = (...images) => must(kind, 'load', 'docker-image', '--name', CLUSTER, ...images);

function createCluster() {
  const clusters = exec(kind, ['get', 'clusters']).stdout.split(/\s+/);
  if (!clusters.includes(CLUSTER)) must(kind, 'create', 'cluster', '--config', 'k8s/cluster.yaml', '--wait', '120s');
  // So that the commands in docs/kubernetes.md need no -n.
  must('kubectl', 'config', 'set-context', `kind-${CLUSTER}`, '--namespace', 'support-inbox');
}

function deploy() {
  const images = [build('postgres', 'infra/postgres'), build('backend', 'backend'), build('web', 'frontend')];
  createCluster();
  load(...images);

  // Order matters: databases, then the schema, then the code that needs it.
  kubectl('apply', '-k', 'k8s/data');
  for (const name of ['statefulset/postgres', 'statefulset/mongo', 'statefulset/rabbitmq', 'deployment/redis', 'deployment/mailpit']) {
    kubectl('rollout', 'status', name, '--timeout=5m');
  }

  kubectl('delete', 'job', 'migrate', '--ignore-not-found');
  kubectl('apply', '-k', 'k8s/migrate');
  if (!run('kubectl', ...CONTEXT, 'wait', '--for=condition=complete', 'job/migrate', '--timeout=2m')) {
    run('kubectl', ...CONTEXT, 'logs', 'job/migrate');
    console.error('\nDừng lại: migrate không xong, nên chưa triển khai bản mới.');
    process.exit(1);
  }

  const processes = ['api', 'intake', 'worker', 'sender', 'assistant', 'web'].map((name) => `deployment/${name}`);
  kubectl('apply', '-k', 'k8s/app');
  // The tag is always v1, so a rebuilt image alone does not look like a change to Kubernetes.
  kubectl('rollout', 'restart', ...processes);
  for (const name of processes) kubectl('rollout', 'status', name, '--timeout=3m');

  console.log('\nXong. Hộp thư: http://localhost:3400 · Mailpit: http://localhost:8425');
}

const [command, tag] = process.argv.slice(2);
if (command === undefined) {
  deploy();
} else if (command === 'image' && /^v\d+$/.test(tag ?? '')) {
  load(build('backend', 'backend', tag));
} else {
  console.error('Cách dùng: node k8s/up.mjs | node k8s/up.mjs image v2');
  process.exit(2);
}
