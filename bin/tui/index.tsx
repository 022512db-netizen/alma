#!/usr/bin/env node
/**
 * Alma TUI Entry Point
 *
 * A beautiful terminal interface for Alma AI assistant.
 */
import React from 'react';
import { render } from 'ink';
import { App } from './App.js';
import { api } from './api/client.js';
import chalk from 'chalk';

async function main() {
  // Check TTY
  if (!process.stdin.isTTY) {
    console.error(
      chalk.red('x') +
        chalk.dim(' Alma TUI requires an interactive terminal.')
    );
    console.error(
      chalk.dim('  Use ') +
        chalk.cyan('alma run') +
        chalk.dim(' for non-interactive mode.')
    );
    process.exit(1);
  }

  // Check if Alma backend is running
  const isRunning = await api.ping();
  if (!isRunning) {
    console.error(
      chalk.red('x') +
        chalk.dim(' Cannot connect to Alma at ') +
        chalk.yellow(api.getBaseUrl())
    );
    console.error(
      chalk.dim('  Is Alma running? Start it first, then try again.')
    );
    process.exit(1);
  }

  // Clear screen
  process.stdout.write('\x1b[2J\x1b[H');

  const { waitUntilExit } = render(React.createElement(App), {
    exitOnCtrlC: false,
  });

  await waitUntilExit();
  
  // Clean exit
  process.stdout.write('\x1b[2J\x1b[H');
  console.log(chalk.dim('\n  Goodbye from Alma\n'));
}

main().catch((err) => {
  console.error(chalk.red('Fatal error:'), err.message);
  process.exit(1);
});
