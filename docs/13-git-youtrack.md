# Git and YouTrack

Status on 11 December 2026: the repository is https://github.com/nalrematvonessahk/reproservice, the tracker is the YouTrack project DEMO at https://nalrematvonesah.youtrack.cloud. The PLAN-xx numbers in backlog.json are the local numbers of the October plan, not issue IDs; the real tasks are DEMO-*.

The procedure that was followed:

1. Create a private GitHub/GitLab repository and invite the members with their personal accounts. Put the URL in the README.
2. Every member sets their own git user.name/user.email. Do not create commits on behalf of other members.
3. Check the package and commit it as the first honestly dated commit. After that, record real changes in small commits.
4. Create a YouTrack project and add the members. Fields: State, Priority, Assignee, Due Date, Type. States: Open → In Progress → Review → Done; Blocked separately. Do not move drafts to Done without a check.
5. Import the prepared tasks or create them by hand. Run scripts/import_youtrack.py without --apply first: it shows the request bodies and sends nothing. A real import needs the URL, the project ID and a token in environment variables. Names/dates/priorities go into the description: assign the real custom fields by hand and check the owners.
6. Branch: a short descriptive name, or task-demo-<n> for a task; the PR contains a link to the task, the criterion and the check. Another member reviews it. main is protected from direct pushes; at least one approval.
7. Before a submission check the links, the approvals and the materials. Create the annotated tag pre-defense-1 only on a checked commit. Next tags: pre-defense-2 and final-pre-defense. Submitted tags are not moved; fixes are a new commit and an agreed additional tag.

## First run on Windows

Open PowerShell in the unpacked folder. `git init -b main` (if the repo does not exist yet), then `git status`. Set your identity, check the files, then `git add .` and `git commit -m "Prepare initial thesis proposal and review materials"`. The remote URL comes from the repository you created; do not paste an invented URL. `git remote add origin <REAL_URL>` and `git push -u origin main` are run after the remote is created.

The API import is based on the [JetBrains documentation](https://www.jetbrains.com/help/youtrack/devportal/api-howto-create-issue.html). The script keeps a log of the created IDs, but after a network error that follows a send, check the server by hand before retrying so as not to create a duplicate. Do not store the token in Git.
