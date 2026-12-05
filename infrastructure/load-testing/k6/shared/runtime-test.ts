// Shared runtime harness for k6 contract tests against local HTTP mocks.
import { spawn } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

export async function runK6<Report>(binary: string, script: URL, output: string, env: Record<string, string>) {
  const child = spawn(binary, ['run', '--quiet', fileURLToPath(script)], {
    env: { ...process.env, ...env, SUMMARY_PATH: output }, stdio: ['ignore', 'pipe', 'pipe'],
  });
  let log = '';
  child.stdout.on('data', (data: Buffer) => { log += data.toString(); });
  child.stderr.on('data', (data: Buffer) => { log += data.toString(); });
  const timeout = setTimeout(() => child.kill('SIGKILL'), 30000);
  let code: number | null;
  try {
    code = await new Promise<number | null>((resolve, reject) => {
      child.on('error', reject);
      child.on('close', resolve);
    });
  } finally { clearTimeout(timeout); }
  try {
    const report = JSON.parse(await readFile(output, 'utf8')) as Report;
    const markdown = await readFile(output.replace(/\.json$/i, '') + '.md', 'utf8');
    return { code, report, markdown, log };
  } catch (error) { throw new Error(`Missing k6 report: ${log}`, { cause: error }); }
}
