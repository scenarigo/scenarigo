import { ChildProcess, spawn } from 'node:child_process';
import * as fs from 'node:fs';
import * as path from 'node:path';
import * as vscode from 'vscode';
import {
  CloseAction,
  ErrorAction,
  ErrorHandler,
  LanguageClient,
  LanguageClientOptions,
  State,
} from 'vscode-languageclient/node';
import { findRunDirectory } from './run';
import { checkLspCommand, expandHome, findExecutable } from './server';

// The extension starts `scenarigo lsp` for YAML files. The server stays
// silent on files without a schemaVersion key, so it coexists with other
// YAML extensions.

let client: LanguageClient | undefined;

// The server processes of the current client: the first one and those the
// client restarted.
let processes: ChildProcess[] = [];

// How long a server process, the first one or a restarted one, has to
// answer initialize. The tests shorten it.
export const timeouts = { startMs: 30_000 };

const running = (p: ChildProcess): boolean => p.exitCode === null && p.signalCode === null;

// end kills a server process that has not exited after a grace period. It
// kills that process only, not processes it started: the client, with the
// processes it starts itself, ends the whole tree.
function end(p: ChildProcess, graceMs = 2000): void {
  setTimeout(() => {
    if (running(p)) {
      p.kill('SIGKILL');
    }
  }, graceMs).unref?.();
}

// workingDir returns the first workspace folder when it is a directory on
// disk, following a symlink, which the client does not for the processes it
// starts: spawn fails in a directory that does not exist.
function workingDir(): string | undefined {
  const uri = vscode.workspace.workspaceFolders?.[0]?.uri;
  if (uri?.scheme !== 'file') {
    return undefined;
  }
  try {
    return fs.statSync(uri.fsPath).isDirectory() ? uri.fsPath : undefined;
  } catch {
    return undefined;
  }
}

// One output channel for every client, so that restarts do not add more.
let output: vscode.OutputChannel | undefined;

// Starts and stops run one after another, so that quick setting changes do
// not leave several servers running.
let queue: Promise<void> = Promise.resolve();

function enqueue(task: () => Promise<void>): Promise<void> {
  queue = queue.then(task, task);
  return queue;
}

// closableChannel wraps an output channel so that writes after dispose are
// dropped: the client forwards the server's stderr to the channel, also
// after it has stopped, and VS Code's channels throw when written to after
// dispose.
function closableChannel(channel: vscode.OutputChannel): vscode.OutputChannel {
  let closed = false;
  const unlessClosed =
    <A extends unknown[]>(write: (...args: A) => void) =>
    (...args: A): void => {
      if (!closed) {
        write(...args);
      }
    };
  return {
    name: channel.name,
    append: unlessClosed((value: string) => channel.append(value)),
    appendLine: unlessClosed((value: string) => channel.appendLine(value)),
    replace: unlessClosed((value: string) => channel.replace(value)),
    clear: unlessClosed(() => channel.clear()),
    show: unlessClosed((column?: vscode.ViewColumn | boolean, preserveFocus?: boolean) =>
      typeof column === 'boolean' || column === undefined ? channel.show(column) : channel.show(column, preserveFocus),
    ),
    hide: unlessClosed(() => channel.hide()),
    dispose: () => {
      closed = true;
      channel.dispose();
    },
  };
}

function configuredPath(): string {
  return vscode.workspace.getConfiguration('scenarigo').get<string>('path') || 'scenarigo';
}

async function startClient(): Promise<void> {
  const configured = configuredPath();
  const command = findExecutable(expandHome(configured));
  if (command === undefined) {
    void vscode.window.showErrorMessage(
      `Scenarigo: cannot find "${configured}". Set scenarigo.path to the absolute path of the scenarigo binary, or put scenarigo on the PATH.`,
    );
    return;
  }
  const problem = await checkLspCommand(command);
  if (problem !== undefined) {
    void vscode.window.showErrorMessage(
      `Scenarigo: "${command}" cannot run the language server (${problem}). Set scenarigo.path to a scenarigo that has the lsp command.`,
    );
    return;
  }
  // A server process that fails before it has answered initialize, the
  // first one or a restarted one, is shut down and not restarted, and the
  // client reports the failure; a client that a setting change replaced is
  // not restarted either. Other failures get the client's
  // default handling, which restarts a crashed server a few times.
  const own: ChildProcess[] = [];
  processes = own;
  let started: LanguageClient | undefined;
  let fallback: ErrorHandler | undefined;
  const current = (): ErrorHandler | undefined =>
    started !== undefined && client === started && started.isRunning() ? fallback : undefined;
  const errorHandler: ErrorHandler = {
    error: (error, message, count) => {
      const handled = current()?.error(error, message, count);
      if (handled !== undefined) {
        return handled;
      }
      // The client shuts down, but it ends only the processes it started.
      own.forEach((p) => end(p, 0));
      return { action: ErrorAction.Shutdown, handled: true };
    },
    closed: () => current()?.closed() ?? { action: CloseAction.DoNotRestart, handled: true },
  };
  const clientOptions: LanguageClientOptions = {
    documentSelector: [{ scheme: 'file', language: 'yaml' }],
    outputChannel: output,
    errorHandler,
    initializationFailedHandler: () => false,
  };
  // The extension starts the server process itself, so that it can end a
  // server that does not answer initialize: a client cannot be stopped
  // while it starts. The server uses stdio, and `scenarigo lsp` takes no
  // --stdio flag.
  const serve = async (): Promise<ChildProcess> => {
    const p = spawn(command, ['lsp'], { cwd: workingDir(), windowsHide: true });
    // A process of the current client that has not started in time, the
    // first one or one the client restarted, is killed: one that has not
    // answered initialize, or whose initialize failed. Node
    // closes the input of a process that has exited, also when another
    // process holds its output open, which closes the connection and fails
    // the start or the restart.
    const timer = setTimeout(() => {
      if (client === started && started?.state !== State.Running && running(p)) {
        output?.appendLine(`Scenarigo: the language server did not start within ${timeouts.startMs / 1000} seconds.`);
        p.kill('SIGKILL');
      }
    }, timeouts.startMs);
    p.on('error', (err) => output?.appendLine(`Scenarigo: ${err.message}`));
    p.on('exit', (code, signal) => {
      clearTimeout(timer);
      output?.appendLine(code !== null ? `Server process exited with code ${code}.` : `Server process exited with signal ${signal}.`);
    });
    own.push(p);
    return p;
  };
  started = new LanguageClient('scenarigo', 'Scenarigo', serve, clientOptions);
  fallback = started.createDefaultErrorHandler();
  client = started;
  try {
    await started.start();
  } catch {
    // The client has shown "couldn't create connection to server", with a
    // link to the output channel that holds the server's stderr, and does
    // not end a server that is still running.
    own.forEach((p) => end(p));
  }
}

async function stopClient(): Promise<void> {
  const stopped = client;
  client = undefined;
  if (stopped === undefined) {
    return;
  }
  const stoppedProcesses = processes;
  processes = [];
  try {
    await (stopped.isRunning() ? stopped.stop() : stopped.dispose());
  } catch {
    // A client whose start failed may throw on stop and on dispose.
  } finally {
    stoppedProcesses.forEach((p) => end(p));
  }
}

// runScenario runs `scenarigo run <file>` as a task. The language server
// shows it as the Run lens of a scenario file; it runs only when the user
// clicks the lens or calls the command. The task runs the binary as a
// process, with the file as an argument: there is no shell to quote for,
// whatever the user's shell is, and each run gets its own directory.
async function runScenario(uri?: string): Promise<void> {
  const target = uri ? vscode.Uri.parse(uri) : vscode.window.activeTextEditor?.document.uri;
  if (!target || target.scheme !== 'file') {
    return;
  }
  const doc = vscode.workspace.textDocuments.find((d) => d.uri.toString() === target.toString());
  if (doc?.isDirty && !(await doc.save())) {
    return;
  }
  const configured = configuredPath();
  const command = findExecutable(expandHome(configured));
  if (command === undefined) {
    void vscode.window.showErrorMessage(
      `Scenarigo: cannot find "${configured}". Set scenarigo.path to the absolute path of the scenarigo binary, or put scenarigo on the PATH.`,
    );
    return;
  }
  const folder = vscode.workspace.getWorkspaceFolder(target);
  if (folder === undefined && vscode.workspace.workspaceFolders === undefined) {
    void vscode.window.showErrorMessage('Scenarigo: open a folder to run scenarios; VS Code runs tasks in a workspace.');
    return;
  }
  // scenarigo run reads scenarigo.yaml from the current directory.
  const cwd = findRunDirectory(target.fsPath, folder?.uri.fsPath, fs.existsSync);
  // VS Code substitutes variables such as ${env:HOME} in the command,
  // arguments and directory of a task, with no way to escape them.
  const substituted = [command, target.fsPath, cwd].find((p) => p.includes('${'));
  if (substituted !== undefined) {
    void vscode.window.showErrorMessage(
      `Scenarigo: cannot run "${target.fsPath}": VS Code would replace the \${...} in the path "${substituted}". Run scenarigo run in a terminal.`,
    );
    return;
  }
  const task = new vscode.Task(
    { type: 'scenarigo', file: target.fsPath },
    folder ?? vscode.TaskScope.Workspace,
    `run ${path.basename(target.fsPath)}`,
    'scenarigo',
    new vscode.ProcessExecution(command, ['run', target.fsPath], { cwd }),
  );
  task.presentationOptions = { reveal: vscode.TaskRevealKind.Always, panel: vscode.TaskPanelKind.Dedicated, clear: true };
  await vscode.tasks.executeTask(task);
}

export async function activate(context: vscode.ExtensionContext): Promise<void> {
  // The output channel is closed after the server has stopped, by
  // deactivate: VS Code disposes the subscriptions without waiting for
  // deactivate, and the client writes to the channel while it stops.
  output = closableChannel(vscode.window.createOutputChannel('Scenarigo'));
  context.subscriptions.push(
    vscode.commands.registerCommand('scenarigo.runScenario', runScenario),
    { dispose: () => void enqueue(stopClient) },
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration('scenarigo.path')) {
        return enqueue(async () => {
          await stopClient();
          await startClient();
        });
      }
      return undefined;
    }),
  );
  await enqueue(startClient);
}

export function deactivate(): Promise<void> {
  return enqueue(async () => {
    await stopClient();
    output?.dispose();
    output = undefined;
  });
}
