import { ChildProcess, spawn } from 'node:child_process';
import * as vscode from 'vscode';
import {
  CloseAction,
  ErrorAction,
  ErrorHandler,
  LanguageClient,
  LanguageClientOptions,
} from 'vscode-languageclient/node';
import { checkLspCommand, expandHome, findExecutable } from './server';

// The extension starts `scenarigo lsp` for YAML files. The server stays
// silent on files without a schemaVersion key, so it coexists with other
// YAML extensions.

let client: LanguageClient | undefined;

// The server processes of the current client: the first one and those the
// client restarted.
let processes: ChildProcess[] = [];

// How long a server has to answer initialize. The tests shorten it.
export const timeouts = { startMs: 30_000 };

// end kills a server process that has not exited after a grace period, as
// the client does with the processes it starts itself.
function end(p: ChildProcess, graceMs = 2000): void {
  setTimeout(() => {
    if (p.exitCode === null && p.signalCode === null) {
      p.kill('SIGKILL');
    }
  }, graceMs).unref?.();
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
// dropped: the client logs the exit of its server process once it has
// stopped, and VS Code's channels throw when written to after dispose.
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

async function startClient(): Promise<void> {
  const configured = vscode.workspace.getConfiguration('scenarigo').get<string>('path') || 'scenarigo';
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
  // client reports that failure once; a client that a setting change
  // replaced is not restarted either. Other failures get the client's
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
  // --stdio flag. It runs in the first workspace folder, as the client's
  // processes do.
  const folder = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
  const serve = async (): Promise<ChildProcess> => {
    const p = spawn(command, ['lsp'], { cwd: typeof folder === 'string' ? folder : undefined, windowsHide: true });
    p.on('error', (err) => output?.appendLine(`Scenarigo: ${err.message}`));
    own.push(p);
    return p;
  };
  started = new LanguageClient('scenarigo', 'Scenarigo', serve, clientOptions);
  fallback = started.createDefaultErrorHandler();
  client = started;
  const starting = started.start().then(
    () => true,
    () => false,
  );
  let timer: NodeJS.Timeout | undefined;
  const timedOut = new Promise<undefined>((resolve) => {
    timer = setTimeout(() => resolve(undefined), timeouts.startMs);
  });
  let ok = await Promise.race([starting, timedOut]);
  clearTimeout(timer);
  if (ok === undefined) {
    // Node closes the input of a process that has exited, also when another
    // process holds its output open, which closes the connection and fails
    // the start.
    output?.appendLine(`Scenarigo: the language server did not answer initialize within ${timeouts.startMs / 1000} seconds.`);
    own.forEach((p) => p.kill('SIGKILL'));
    ok = await starting;
  }
  if (!ok) {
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
    // A client whose start failed throws on stop and on dispose.
  } finally {
    stoppedProcesses.forEach((p) => end(p));
  }
}

export async function activate(context: vscode.ExtensionContext): Promise<void> {
  // The output channel is closed after the server has stopped, by
  // deactivate: VS Code disposes the subscriptions without waiting for
  // deactivate, and the client writes to the channel while it stops.
  output = closableChannel(vscode.window.createOutputChannel('Scenarigo'));
  context.subscriptions.push(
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
