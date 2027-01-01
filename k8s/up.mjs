// Builds the images, creates the local cluster if needed and deploys everything. Safe to run again:
// it is also how a change is deployed. Every command is printed, so each can be run by hand.
//
//   node k8s/up.mjs                 build, load and deploy
//   node k8s/up.mjs image v2        only build the backend as v2 and load it, to practise a rollout
//
// Remove everything, including the data: kind delete cluster --name support-inbox
import { spawn, spawnSync } from 'node:child_process';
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

// Prints the command, then its output once it is done, so that parallel commands do not mix.
function run(command, ...args) {
  return new Promise((resolve) => {
    const child = spawn(command, args, { cwd: ROOT });
    let output = '';
    child.stdout.on('data', (data) => (output += data));
    child.stderr.on('data', (data) => (output += data));
    const done = (ok) => {
      console.log(`\n> ${command} ${args.join(' ')}\n${output.trimEnd()}`);
      resolve(ok);
    };
    child.on('error', (error) => {
      output += error.message;
      done(false);
    });
    child.on('close', (code) => done(code === 0));
  });
}

async function must(command, ...args) {
  if (!(await run(command, ...args))) {
    console.error('\nDừng lại: lệnh trên bị lỗi.');
    process.exit(1);
  }
}

const kubectl = (...args) => must('kubectl', ...CONTEXT, ...args);
const rollouts = (names) => Promise.all(names.map((name) => kubectl('rollout', 'status', name, '--timeout=5m')));

// The names differ from compose on purpose: building here must not change the demo's images.
async function build(name, context, tag = 'v1') {
  const image = `support-inbox-k8s-${name}:${tag}`;
  await must('docker', 'build', '--quiet', '--tag', image, context);
  return image;
}

const load = (...images) => must(kind, 'load', 'docker-image', '--name', CLUSTER, ...images);

async function createCluster() {
  const clusters = exec(kind, ['get', 'clusters']).stdout.split(/\s+/);
  if (!clusters.includes(CLUSTER)) await must(kind, 'create', 'cluster', '--config', 'k8s/cluster.yaml', '--wait', '120s');
  // So that the commands in docs/kubernetes.md need no -n.
  await must('kubectl', 'config', 'set-context', `kind-${CLUSTER}`, '--namespace', 'support-inbox');
}

async function deploy() {
  console.log('Build image và tạo cluster. Lần đầu mất vài phút.');
  // These do not depend on each other.
  const [images] = await Promise.all([
    Promise.all([build('postgres', 'infra/postgres'), build('backend', 'backend'), build('web', 'frontend')]),
    createCluster(),
  ]);
  await load(...images);

  // From here the order matters: databases, then the schema, then the code that needs it.
  await kubectl('apply', '-k', 'k8s/data');
  await rollouts(['statefulset/postgres', 'statefulset/mongo', 'statefulset/rabbitmq', 'deployment/redis', 'deployment/mailpit']);

  await kubectl('delete', 'job', 'migrate', '--ignore-not-found');
  await kubectl('apply', '-k', 'k8s/migrate');
  if (!(await run('kubectl', ...CONTEXT, 'wait', '--for=condition=complete', 'job/migrate', '--timeout=2m'))) {
    await run('kubectl', ...CONTEXT, 'logs', 'job/migrate');
    console.error('\nDừng lại: migrate không xong, nên chưa triển khai bản mới.');
    process.exit(1);
  }

  const processes = ['api', 'intake', 'worker', 'sender', 'assistant', 'web'].map((name) => `deployment/${name}`);
  const isUpdate = exec('kubectl', [...CONTEXT, 'get', 'deployment/web']).status === 0;
  await kubectl('apply', '-k', 'k8s/app');
  // The tag is always v1, so a rebuilt image alone does not look like a change to Kubernetes.
  if (isUpdate) await kubectl('rollout', 'restart', ...processes);
  await rollouts(processes);

  console.log('\nXong. Hộp thư: http://localhost:3500 · Mailpit: http://localhost:8525');
}

const [command, tag] = process.argv.slice(2);
if (command === undefined) {
  await deploy();
} else if (command === 'image' && /^v\d+$/.test(tag ?? '')) {
  await load(await build('backend', 'backend', tag));
} else {
  console.error('Cách dùng: node k8s/up.mjs | node k8s/up.mjs image v2');
  process.exit(2);
}
