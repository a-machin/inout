# Security

## Reporting a problem

Please don't put the details of a security problem in an issue, where anybody can read them.

1. On the [repo's Security page](https://github.com/a-machin/inout/security), choose "Report a vulnerability" if it's there. Only you and the maintainer can see what you write.
2. If it isn't there, [open an issue](https://github.com/a-machin/inout/issues/new) that says only that you'd like a private way to get in touch about a security problem. Leave out what the problem is and where.

In the private report, say which version you have (`inout version`), what somebody could do with the problem, and the steps to show it. Leave out real passwords, keys and names.

InOut has one maintainer, so there's no promised time for an answer. Fixes go into the newest release only.

## What InOut trusts

InOut runs as you, and so does everything in its tabs. Any program that runs as you can do what you can, and that includes an agent that can run commands. InOut's questions, and its limits on what one session can do to another, guard against a mistake or an agent that has been misled. They aren't a wall against a program that sets out to get round them.

So these aren't security problems by themselves:

- a program you ran, or an agent you let run commands, reading your files or changing your InOut settings
- a plugin you installed and approved doing what its permissions allow

These are, and we'd like to hear about them:

- text from outside, such as a web page, a file, a post or a program's output, making InOut run something or answer a question that's yours
- another user of the same computer reaching your tabs
- a password or key that InOut says it hides, showing or being kept
- an update that installs something other than a release from this repo
