---
name: google-drive
description: Browse, search and read the user's Google Drive — My Drive, Shared with me and shared drives — through the Google account signed in to Alma's browser; no OAuth setup, no rclone. Lists folders, searches file names and the text inside documents/PDFs, downloads files or exports Docs/Sheets/Slides (md, pdf, docx, xlsx, csv, pptx) to a local path, and tracks what changed since last time for incremental sync. Use whenever the user mentions Google Drive, 云端硬盘, a drive.google.com / docs.google.com link, or files they keep in Drive.
allowed-tools:
  - Bash
  - Read
description-zh: "浏览、搜索、读取你的 Google 云端硬盘，用 Alma 浏览器里登录的账号，不用另外授权"
description-ja: "Google ドライブを閲覧・検索・読み込み。Alma のブラウザでログイン済みのアカウントを使い、追加の認証は不要"
---

# Google Drive

Drive is reached through the In-App Browser's own Google login: a `drive.google.com` tab calls the Drive API with the page's session, the same way the Drive web app does. Nothing is installed and no token is stored.

## Setup (once per session)

```bash
alma iab goto https://drive.google.com/drive/my-drive
alma iab eval "location.hostname + ' | ' + document.title"
```

If the page shows a Google sign-in screen, ask the user to sign in there (in the sidebar browser) and wait. For a second Google account open `https://drive.google.com/drive/u/1/my-drive`; the script follows the `/u/N/` in the tab's URL.

## Commands

Every call runs `scripts/drive.js` (path relative to this skill's directory) in that tab and returns JSON:

```bash
D="$(cat scripts/drive.js)"
alma iab eval "$D('ls')"                                  # My Drive root: folders first
alma iab eval "$D('ls', '<folderId>')"                    # a folder
alma iab eval "$D('search', '季度报告')"                    # names AND text inside docs/PDFs
alma iab eval "$D('name', 'invoice')"                     # file names only, newest first
alma iab eval "$D('recent', null, {limit: 20})"           # what the user opened lately
alma iab eval "$D('q', \"mimeType = 'application/pdf' and modifiedTime > '2026-11-01T00:00:00'\")"
alma iab eval "$D('info', '<fileId>')"                    # metadata + a download URL
alma iab eval "$D('url', '<fileId>', {format: 'pdf'})"    # export format for Google files
```

- Lists return `{files: [{id, name, type, size, modified, parents, link}], next}`. When `next` is set there are more: pass `{page: '<next>'}` to get them. `limit` is up to 1000.
- `type` is the MIME type, with Google's own kinds shortened: `google-folder`, `google-document`, `google-spreadsheet`, `google-presentation`.
- A link the user pastes holds the id: `drive.google.com/file/d/<id>/…`, `docs.google.com/document/d/<id>/…`, `drive.google.com/drive/folders/<id>`.
- Shared drives and "Shared with me" items are included in searches.

## Reading a file

`info` / `url` return `download`, a URL that `alma iab download` fetches with the same login:

```bash
alma iab download '<download url>' --out ~/Downloads/<name>
```

- Google Docs export as `md` by default (also `pdf`, `docx`, `txt`, `html`, `odt`, `rtf`, `epub`); Sheets as `xlsx` (`csv`, `tsv`, `ods`, `pdf`; `csv` is the first sheet only); Slides as `pptx` (`pdf`, `txt`, `odp`).
- Other files (PDF, images, Office files, zips…) download as they are.
- `download` is `null` for folders, forms and other things that have no bytes.
- Then read the local file as usual: `Read` for text/images/PDFs, or the user's tools for the rest.

To work on a whole folder, `ls` it (recursing into `google-folder` rows), download each file into a matching local folder, and work there.

## Keeping a local copy in sync

```bash
alma iab eval "$D('changes')"            # → {token}: remember it next to the local copy
alma iab eval "$D('changes', '<token>')" # → {changes: [...], token}: what changed since, and the new token
```

Each change is a file row (download it again) or `{id, removed: true}` (trashed or deleted: remove the local copy). Store the returned token, e.g. in `.drive-sync.json` in the local folder, so the next sync only fetches what changed.

## Rules

- Read-only: this skill never uploads, moves, renames, shares or deletes anything in Drive. If the user asks for that, do it in the Drive page itself with the `browser` skill, and confirm first.
- A Drive is private. Read only the files the task needs, and don't repeat file names or contents to anyone but the user.
- Errors come back as text: `Drive error 404` means the id is wrong or this account can't see it (maybe another `/u/N/` account); a sign-in message means the browser lost its Google session.
