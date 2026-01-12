#!/usr/bin/env npx tsx

/**
 * Post-release Postmortem Generator
 *
 * This script analyzes fix commits in a release and generates new postmortem reports.
 *
 * Usage:
 *   ANTHROPIC_API_KEY=xxx npx tsx scripts/postmortem-generate.ts [base_ref] [head_ref]
 *
 * Example:
 *   npx tsx scripts/postmortem-generate.ts v0.0.200 v0.0.205
 */

import Anthropic from '@anthropic-ai/sdk';
import { execSync } from 'child_process';
import * as fs from 'fs';
import * as path from 'path';

const POSTMORTEM_DIR = path.join(process.cwd(), 'postmortem');

interface CommitInfo {
    hash: string;
    message: string;
    diff: string;
    date: string;
}

interface PostmortemCategory {
    title: string;
    commits: CommitInfo[];
    severity: string;
}

function getFixCommitsBetween(baseRef: string, headRef: string): CommitInfo[] {
    try {
        const output = execSync(`git log --oneline --grep="fix" ${baseRef}..${headRef} 2>/dev/null || git log --oneline --grep="fix" -50`, {
            encoding: 'utf-8',
        });
        const lines = output.trim().split('\n').filter(Boolean);

        return lines.map(line => {
            const [hash, ...messageParts] = line.split(' ');
            const message = messageParts.join(' ');

            let diff = '';
            let date = '';
            try {
                diff = execSync(`git show --stat ${hash}`, {
                    encoding: 'utf-8',
                    maxBuffer: 1024 * 1024,
                }).slice(0, 3000);
                date = execSync(`git show -s --format=%ci ${hash}`, {
                    encoding: 'utf-8',
                }).trim();
            } catch {
                // Ignore errors
            }

            return { hash, message, diff, date };
        });
    } catch {
        return [];
    }
}

function getNextPostmortemId(): number {
    if (!fs.existsSync(POSTMORTEM_DIR)) {
        fs.mkdirSync(POSTMORTEM_DIR, { recursive: true });
        return 1;
    }

    const files = fs.readdirSync(POSTMORTEM_DIR).filter(f => f.match(/^\d{3}-.*\.md$/));
    if (files.length === 0) return 1;

    const maxId = Math.max(
        ...files.map(f => {
            const match = f.match(/^(\d{3})/);
            return match ? parseInt(match[1], 10) : 0;
        })
    );

    return maxId + 1;
}

function loadExistingPostmortems(): string {
    if (!fs.existsSync(POSTMORTEM_DIR)) {
        return '';
    }

    const files = fs.readdirSync(POSTMORTEM_DIR).filter(f => f.endsWith('.md') && f !== 'README.md');
    const summaries: string[] = [];

    for (const file of files.slice(-10)) {
        // Only load recent 10
        const content = fs.readFileSync(path.join(POSTMORTEM_DIR, file), 'utf-8');
        const titleMatch = content.match(/^# .*?: (.+)$/m);
        summaries.push(`- ${file}: ${titleMatch?.[1] || 'Unknown'}`);
    }

    return summaries.join('\n');
}

async function categorizeCommits(commits: CommitInfo[]): Promise<PostmortemCategory[]> {
    const client = new Anthropic();

    const commitsInfo = commits
        .slice(0, 50)
        .map(c => `[${c.hash}] ${c.message}\nDate: ${c.date}\nFiles: ${c.diff.slice(0, 500)}`)
        .join('\n\n---\n\n');

    const response = await client.messages.create({
        model: 'claude-sonnet-4-20250514',
        max_tokens: 4096,
        messages: [
            {
                role: 'user',
                content: `You are an expert at analyzing software fix commits and categorizing them into incident groups.

## Fix Commits to Analyze
${commitsInfo}

## Task
Group these fix commits into logical incident categories. Each category should represent a coherent issue that required multiple fixes.

Criteria for grouping:
1. Related functionality or feature area
2. Similar root cause or symptom
3. Sequential fixes that build on each other
4. Commits fixing the same underlying issue

Respond in JSON format:
{
  "categories": [
    {
      "title": "Short descriptive title in Chinese",
      "severity": "P0|P1|P2|P3",
      "commitHashes": ["hash1", "hash2", ...]
    }
  ]
}

Severity levels:
- P0: Data security or complete feature failure
- P1: Major feature affected, impacts many users
- P2: Feature impaired but has workaround
- P3: Minor issue, limited impact

Only create categories with 2+ related commits. Single isolated fixes should be ignored.`,
            },
        ],
    });

    const content = response.content[0];
    if (content.type !== 'text') {
        return [];
    }

    try {
        const jsonMatch = content.text.match(/\{[\s\S]*\}/);
        if (jsonMatch) {
            const parsed = JSON.parse(jsonMatch[0]);
            const commitMap = new Map(commits.map(c => [c.hash, c]));

            return parsed.categories.map((cat: { title: string; severity: string; commitHashes: string[] }) => ({
                title: cat.title,
                severity: cat.severity,
                commits: cat.commitHashes.map((h: string) => commitMap.get(h)).filter((c: CommitInfo | undefined): c is CommitInfo => c !== undefined),
            }));
        }
    } catch (e) {
        console.error('Failed to parse categories:', e);
    }

    return [];
}

async function generatePostmortem(category: PostmortemCategory, id: number, existingPostmortems: string): Promise<string> {
    const client = new Anthropic();

    const commitsDetail = category.commits.map(c => `### ${c.hash}: ${c.message}\nDate: ${c.date}\n\`\`\`\n${c.diff}\n\`\`\``).join('\n\n');

    const response = await client.messages.create({
        model: 'claude-sonnet-4-20250514',
        max_tokens: 8192,
        messages: [
            {
                role: 'user',
                content: `You are an expert at writing professional postmortem reports for software incidents.

## Existing Postmortems (for reference)
${existingPostmortems}

## Incident Information
Title: ${category.title}
Severity: ${category.severity}
Number of Fixes: ${category.commits.length}

## Commits Detail
${commitsDetail}

## Task
Write a detailed postmortem report in Chinese following this structure:

# Postmortem: ${category.title}

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-${String(id).padStart(3, '0')} |
| **严重级别** | ${category.severity} |
| **影响范围** | [describe affected users/features] |
| **发生时间** | [date range from commits] |
| **持续时间** | [duration] |
| **修复 Commits** | ${category.commits.length} 个 |

## 事故描述

[Detailed description of what went wrong]

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
[Timeline of each fix commit]

## 根因分析

### 问题 1: [Problem Title]

**问题**：[Description]

**修复**：
\`\`\`typescript
// Code snippet showing the fix
\`\`\`

[Repeat for each major problem]

## 用户影响

| 影响类型 | 描述 |
|---------|------|
[Impact table]

## 经验教训

### 1. [Lesson Title]
[Description with actionable items]

## 预防措施

### 短期
- [ ] [Action item]

### 长期
- [ ] [Action item]

## 相关文档

- [File paths and references]

---

Write a complete, professional postmortem following this format exactly. Include actual code snippets from the commits when relevant.`,
            },
        ],
    });

    const content = response.content[0];
    if (content.type !== 'text') {
        return '';
    }

    return content.text;
}

function updateReadme(newReports: Array<{ id: number; title: string; severity: string; count: number }>): void {
    const readmePath = path.join(POSTMORTEM_DIR, 'README.md');
    if (!fs.existsSync(readmePath)) {
        return;
    }

    let content = fs.readFileSync(readmePath, 'utf-8');

    // Update report count
    const countMatch = content.match(/\*报告总数: (\d+)\*/);
    if (countMatch) {
        const newCount = parseInt(countMatch[1], 10) + newReports.length;
        content = content.replace(/\*报告总数: \d+\*/, `*报告总数: ${newCount}*`);
    }

    // Update date
    const today = new Date().toISOString().split('T')[0];
    content = content.replace(/\*最后更新: .+\*/, `*最后更新: ${today}*`);

    fs.writeFileSync(readmePath, content);
}

async function main() {
    const baseRef = process.argv[2];
    const headRef = process.argv[3] || 'HEAD';
    const dryRun = process.argv.includes('--dry-run');

    if (!baseRef) {
        console.error('Usage: npx tsx scripts/postmortem-generate.ts <base_ref> [head_ref] [--dry-run]');
        console.error('Example: npx tsx scripts/postmortem-generate.ts v0.0.200 v0.0.205');
        process.exit(1);
    }

    console.log(`🔍 Analyzing fix commits from ${baseRef} to ${headRef}...`);

    // Get fix commits
    const commits = getFixCommitsBetween(baseRef, headRef);
    console.log(`📝 Found ${commits.length} fix commits`);

    if (commits.length < 2) {
        console.log('✅ Not enough fix commits to generate postmortems (need at least 2)');
        process.exit(0);
    }

    // Dry run mode
    if (dryRun) {
        console.log('\n🔍 DRY RUN MODE - Skipping Claude API call');
        console.log('\n📋 Fix commits to analyze:');
        commits.slice(0, 10).forEach(c => console.log(`   [${c.hash}] ${c.message}`));
        if (commits.length > 10) {
            console.log(`   ... and ${commits.length - 10} more`);
        }
        console.log(`\n📁 Next postmortem ID would be: PM-${String(getNextPostmortemId()).padStart(3, '0')}`);
        console.log('\n✅ Dry run complete');
        process.exit(0);
    }

    // Check for API key
    if (!process.env.ANTHROPIC_API_KEY) {
        console.error('\n❌ ANTHROPIC_API_KEY environment variable is not set');
        console.error('   Use --dry-run to test without API call');
        process.exit(1);
    }

    // Categorize commits
    console.log('🤖 Categorizing commits with Claude...');
    const categories = await categorizeCommits(commits);
    console.log(`📊 Found ${categories.length} incident categories`);

    if (categories.length === 0) {
        console.log('✅ No incident categories identified');
        process.exit(0);
    }

    // Load existing postmortems for context
    const existingPostmortems = loadExistingPostmortems();

    // Generate postmortems
    let nextId = getNextPostmortemId();
    const newReports: Array<{ id: number; title: string; severity: string; count: number }> = [];

    for (const category of categories) {
        if (category.commits.length < 2) continue;

        console.log(`\n📝 Generating postmortem for: ${category.title}`);

        const postmortem = await generatePostmortem(category, nextId, existingPostmortems);
        if (!postmortem) continue;

        // Generate filename
        const slug = category.title
            .toLowerCase()
            .replace(/[^a-z0-9\u4e00-\u9fa5]+/g, '-')
            .replace(/^-|-$/g, '')
            .slice(0, 50);

        const filename = `${String(nextId).padStart(3, '0')}-${slug}.md`;
        const filepath = path.join(POSTMORTEM_DIR, filename);

        fs.writeFileSync(filepath, postmortem);
        console.log(`   ✅ Created: ${filename}`);

        newReports.push({
            id: nextId,
            title: category.title,
            severity: category.severity,
            count: category.commits.length,
        });

        nextId++;
    }

    // Update README
    if (newReports.length > 0) {
        updateReadme(newReports);
        console.log('\n📚 Updated README.md');
    }

    console.log(`\n✅ Generated ${newReports.length} new postmortem report(s)`);

    // Output summary for GitHub Actions
    if (process.env.GITHUB_OUTPUT) {
        const summary = newReports.map(r => `PM-${String(r.id).padStart(3, '0')}: ${r.title}`).join(', ');
        fs.appendFileSync(process.env.GITHUB_OUTPUT, `reports=${summary}\n`);
        fs.appendFileSync(process.env.GITHUB_OUTPUT, `count=${newReports.length}\n`);
    }
}

main().catch(err => {
    console.error('Error:', err);
    process.exit(1);
});
