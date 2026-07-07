#!/usr/bin/env npx tsx

/**
 * Pre-release Postmortem Check
 *
 * This script analyzes commits in a release to check if any might trigger
 * issues documented in existing postmortem reports.
 *
 * Uses the DeepSeek API (OpenAI-compatible Chat Completions endpoint).
 *
 * Usage:
 *   DEEPSEEK_API_KEY=xxx npx tsx scripts/postmortem-check.ts [base_ref] [head_ref]
 *
 * Example:
 *   npx tsx scripts/postmortem-check.ts v0.0.200 HEAD
 */

import OpenAI from 'openai';
import { execSync } from 'child_process';
import * as fs from 'fs';
import * as path from 'path';

const POSTMORTEM_DIR = path.join(process.cwd(), 'postmortem');

// DeepSeek is OpenAI-compatible via its Chat Completions endpoint.
const DEEPSEEK_BASE_URL = process.env.DEEPSEEK_BASE_URL || 'https://api.deepseek.com';
const DEEPSEEK_MODEL = process.env.DEEPSEEK_MODEL || 'deepseek-v4-pro';

function createClient(): OpenAI {
    return new OpenAI({
        apiKey: process.env.DEEPSEEK_API_KEY,
        baseURL: DEEPSEEK_BASE_URL,
    });
}

interface PostmortemSummary {
    id: string;
    title: string;
    severity: string;
    rootCauses: string[];
    lessonsLearned: string[];
    filesInvolved: string[];
}

function getCommitsBetween(baseRef: string, headRef: string): string[] {
    try {
        const output = execSync(`git log --oneline ${baseRef}..${headRef} 2>/dev/null || git log --oneline -50`, { encoding: 'utf-8' });
        return output.trim().split('\n').filter(Boolean);
    } catch {
        console.error('Failed to get commits, using recent 50');
        const output = execSync('git log --oneline -50', { encoding: 'utf-8' });
        return output.trim().split('\n').filter(Boolean);
    }
}

function getCommitDiff(commitHash: string): string {
    try {
        const output = execSync(`git show --stat ${commitHash}`, {
            encoding: 'utf-8',
            maxBuffer: 1024 * 1024,
        });
        return output.slice(0, 2000); // Limit size
    } catch {
        return '';
    }
}

function loadPostmortems(): PostmortemSummary[] {
    const summaries: PostmortemSummary[] = [];

    if (!fs.existsSync(POSTMORTEM_DIR)) {
        return summaries;
    }

    const files = fs.readdirSync(POSTMORTEM_DIR).filter(f => f.endsWith('.md') && f !== 'README.md');

    for (const file of files) {
        const content = fs.readFileSync(path.join(POSTMORTEM_DIR, file), 'utf-8');

        // Extract key information from postmortem
        const idMatch = file.match(/^(\d+)-/);
        const titleMatch = content.match(/^# .*?: (.+)$/m);
        const severityMatch = content.match(/\*\*严重级别\*\*\s*\|\s*(.+?)\s*\|/);

        // Extract root causes section
        const rootCausesMatch = content.match(/## 根因分析([\s\S]*?)(?=##|$)/);
        const rootCauses = rootCausesMatch ? rootCausesMatch[1].match(/### 问题 \d+.*?(?=### 问题|\n## |$)/gs)?.map(s => s.slice(0, 500)) || [] : [];

        // Extract lessons learned
        const lessonsMatch = content.match(/## 经验教训([\s\S]*?)(?=##|$)/);
        const lessonsLearned = lessonsMatch
            ? lessonsMatch[1]
                  .split('\n')
                  .filter(l => l.startsWith('- ') || l.startsWith('### '))
                  .slice(0, 10)
            : [];

        // Extract files involved
        const filesMatch = content.match(/相关文档([\s\S]*?)(?=##|$)/);
        const filesInvolved = filesMatch?.[1]?.match(/`[^`]+`/g)?.map(f => f.replace(/`/g, '')) || [];

        summaries.push({
            id: `PM-${idMatch?.[1] || '000'}`,
            title: titleMatch?.[1] || file,
            severity: severityMatch?.[1] || 'Unknown',
            rootCauses,
            lessonsLearned,
            filesInvolved,
        });
    }

    return summaries;
}

async function analyzeWithLLM(
    commits: string[],
    commitDiffs: Map<string, string>,
    postmortems: PostmortemSummary[]
): Promise<{
    hasIssues: boolean;
    issues: Array<{
        commit: string;
        postmortemId: string;
        reason: string;
        recommendation: string;
    }>;
}> {
    const client = createClient();

    const postmortemSummary = postmortems
        .map(
            pm => `
### ${pm.id}: ${pm.title} (${pm.severity})
Root Causes: ${pm.rootCauses.join('; ').slice(0, 500)}
Lessons: ${pm.lessonsLearned.join('; ').slice(0, 300)}
Files: ${pm.filesInvolved.join(', ')}
`
        )
        .join('\n');

    const commitsInfo = commits
        .slice(0, 30) // Limit to 30 commits
        .map(c => {
            const hash = c.split(' ')[0];
            const diff = commitDiffs.get(hash) || '';
            return `${c}\n${diff}`;
        })
        .join('\n---\n');

    const response = await client.chat.completions.create({
        model: DEEPSEEK_MODEL,
        max_tokens: 8192,
        response_format: { type: 'json_object' },
        messages: [
            {
                role: 'user',
                content: `You are a code review expert. Analyze the following commits and check if any of them might trigger issues documented in the postmortem reports.

## Postmortem Reports Summary
${postmortemSummary}

## Commits to Analyze
${commitsInfo}

## Task
Identify commits that might trigger known issues based on:
1. Modifying files mentioned in postmortems without addressing the root causes
2. Introducing patterns that were identified as problematic
3. Missing safeguards that postmortems recommended

Respond in JSON format:
{
  "hasIssues": boolean,
  "issues": [
    {
      "commit": "commit hash and message",
      "postmortemId": "PM-XXX",
      "reason": "why this commit might trigger the issue",
      "recommendation": "what should be fixed"
    }
  ]
}

If no issues found, return {"hasIssues": false, "issues": []}`,
            },
        ],
    });

    const text = response.choices[0]?.message?.content || '';

    try {
        // Extract JSON from response
        const jsonMatch = text.match(/\{[\s\S]*\}/);
        if (jsonMatch) {
            return JSON.parse(jsonMatch[0]);
        }
    } catch (e) {
        console.error('Failed to parse LLM response:', e);
    }

    return { hasIssues: false, issues: [] };
}

async function main() {
    const baseRef = process.argv[2] || 'HEAD~50';
    const headRef = process.argv[3] || 'HEAD';
    const dryRun = process.argv.includes('--dry-run');

    console.log(`🔍 Analyzing commits from ${baseRef} to ${headRef}...`);

    // Load postmortems
    const postmortems = loadPostmortems();
    console.log(`📚 Loaded ${postmortems.length} postmortem reports`);

    if (postmortems.length === 0) {
        console.log('✅ No postmortems to check against');
        process.exit(0);
    }

    // Get commits
    const commits = getCommitsBetween(baseRef, headRef);
    console.log(`📝 Found ${commits.length} commits to analyze`);

    if (commits.length === 0) {
        console.log('✅ No commits to analyze');
        process.exit(0);
    }

    // Get diffs for each commit
    const commitDiffs = new Map<string, string>();
    for (const commit of commits.slice(0, 30)) {
        const hash = commit.split(' ')[0];
        commitDiffs.set(hash, getCommitDiff(hash));
    }

    // Dry run mode - skip API call
    if (dryRun) {
        console.log('\n🔍 DRY RUN MODE - Skipping DeepSeek API call');
        console.log('\n📋 Would analyze these commits:');
        commits.slice(0, 10).forEach(c => console.log(`   ${c}`));
        if (commits.length > 10) {
            console.log(`   ... and ${commits.length - 10} more`);
        }
        console.log('\n📚 Against these postmortems:');
        postmortems.slice(0, 5).forEach(pm => console.log(`   ${pm.id}: ${pm.title}`));
        if (postmortems.length > 5) {
            console.log(`   ... and ${postmortems.length - 5} more`);
        }
        console.log('\n✅ Dry run complete');
        process.exit(0);
    }

    // Check for API key
    if (!process.env.DEEPSEEK_API_KEY) {
        console.error('\n❌ DEEPSEEK_API_KEY environment variable is not set');
        console.error('   Use --dry-run to test without API call');
        process.exit(1);
    }

    // Analyze with LLM
    console.log('🤖 Analyzing with DeepSeek...');
    const result = await analyzeWithLLM(commits, commitDiffs, postmortems);

    if (result.hasIssues) {
        console.log('\n⚠️  POTENTIAL ISSUES FOUND:\n');
        for (const issue of result.issues) {
            console.log(`━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━`);
            console.log(`📌 Commit: ${issue.commit}`);
            console.log(`📋 Related Postmortem: ${issue.postmortemId}`);
            console.log(`❓ Reason: ${issue.reason}`);
            console.log(`💡 Recommendation: ${issue.recommendation}`);
        }
        console.log(`\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━`);
        console.log(`\n❌ Found ${result.issues.length} potential issue(s). Please review before release.`);

        // Output issues to a file for CI to use
        const issuesForFix = result.issues.map(issue => {
            const pm = postmortems.find(p => p.id === issue.postmortemId);
            return {
                ...issue,
                postmortemFile: pm ? `postmortem/${issue.postmortemId.replace('PM-', '').padStart(3, '0')}-*.md` : null,
                lessonsLearned: pm?.lessonsLearned || [],
            };
        });

        const outputPath = path.join(process.cwd(), '.postmortem-issues.json');
        fs.writeFileSync(outputPath, JSON.stringify(issuesForFix, null, 2));
        console.log(`\n📄 Issues written to ${outputPath}`);

        // Output to GITHUB_OUTPUT if available
        if (process.env.GITHUB_OUTPUT) {
            const issuesSummary = result.issues.map(i => `${i.postmortemId}: ${i.reason}`).join(' | ');
            fs.appendFileSync(process.env.GITHUB_OUTPUT, `has_issues=true\n`);
            fs.appendFileSync(process.env.GITHUB_OUTPUT, `issues_count=${result.issues.length}\n`);
            fs.appendFileSync(process.env.GITHUB_OUTPUT, `issues_summary=${issuesSummary.slice(0, 500)}\n`);
        }

        process.exit(1);
    } else {
        console.log('\n✅ No potential issues found. Safe to release!');
        if (process.env.GITHUB_OUTPUT) {
            fs.appendFileSync(process.env.GITHUB_OUTPUT, `has_issues=false\n`);
        }
        process.exit(0);
    }
}

main().catch(err => {
    console.error('Error:', err);
    process.exit(1);
});
