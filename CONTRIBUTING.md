# Contributing

When contributing to this repository, please first discuss the change you wish to make via issue,
email, or any other method with the owners of this repository before making a change. 

Follow the [Code of Conduct](CODE_OF_CONDUCT.md) in all project interactions.
Report suspected vulnerabilities privately using [SECURITY.md](SECURITY.md).

## Pull Request Process

1. Ensure any install or build dependencies are removed before the end of the layer when doing a 
   build.
2. Update the README.md with details of changes to the interface, this includes new environment 
   variables, exposed ports, useful file locations and container parameters.
3. For release changes, update affected versions in examples and documentation.
   The project uses [Semantic Versioning](https://semver.org/).
   Follow [RELEASE.md](RELEASE.md) for the Release PR and publication procedure.
4. Before merge, obtain approval from two distinct developers other than the PR
   author. Every contribution commit requires its author's DCO sign-off. These
   requirements also apply to maintainer-authored changes. Request a maintainer
   to merge if you lack permission.
   
*  Detailed instructions to help new developers setup the development/test environment can be found [here](./README.md#-development)
*  Contributors can also [email the developers](mailto:loxilb-devel@netlox.io), check [GitHub issues](https://github.com/netlox-dev/loxilb-agent/issues), or visit the LoxiLB [forum](https://www.loxilb.io/forum) or [Slack channel](https://netlox.slack.com/archives/C03J0JSGBAN).

## Worktrees and Linux verification

Use a dedicated Git worktree and a purpose-based branch name such as
`feat/gpu-attribution`, `fix/reader-shutdown` or `docs/monitoring-guide`.
The `codex/` prefix is prohibited for project branches.

Use macOS for editing, inspection and transfer. Run builds, tests, linters
and documentation or template validation on the designated Linux testbed.
Use a separate Linux worktree at the same full base commit and transfer only
the intended changes. Follow [AGENTS.md](AGENTS.md) for project workflow.

In the [pull request template](.github/PULL_REQUEST_TEMPLATE.md), record the
tested revision, commands, environment and actual results. Include the
kernel, architecture and GPU driver or CUDA versions when relevant. Report
blocked and skipped checks with their reasons. Keep credentials, private
infrastructure details and internal review evidence out of the PR.

### Automated pull request checks

The PR policy workflow runs three checks on pull requests targeting `main`.

| Check | Scope |
| --- | --- |
| `dco` | Each commit introduced by the PR needs a `Signed-off-by` trailer whose email matches the author's email. |
| `hygiene gate` | Detects AI co-author credits and session links in PR commits, flags changes under private workspace paths, and checks Release PR version headings. |
| `secret-scan` | Gitleaks scans introduced commits. Findings are withheld from the workflow log. Follow [SECURITY.md](SECURITY.md) for suspected exposure. |

The checks cover the PR changes. Existing `main` history requires a separate
review. Keep workflow and policy changes in the PR review scope.

## Sign Your Commits

[Instructions](https://contribute.cncf.io/maintainers/github/templates/required/contributing/sign-your-commits)

### DCO
Licensing is important to open source projects. It provides some assurances that
the software will continue to be available based under the terms that the
author(s) desired. We require that contributors sign off on commits submitted to
our project's repositories. The [Developer Certificate of Origin
(DCO)](https://developercertificate.org/) is a way to certify that you wrote and
have the right to contribute the code you are submitting to the project.

You sign-off by adding the following to your commit messages. Your sign-off must
match the git user and email associated with the commit.

    This is my commit message

    Signed-off-by: Your Name <your.name@example.com>

Git has a `-s` command line option to do this automatically:

    git commit -s -m 'This is my commit message'

If you forgot to do this and have not yet pushed your changes to the remote
repository, you can amend your commit with the sign-off by running 

    git commit --amend -s 

## Code of Conduct

### Our Pledge

In the interest of fostering an open and welcoming environment, we as
contributors and maintainers pledge to making participation in our project and
our community a harassment-free experience for everyone, regardless of age, body
size, disability, ethnicity, gender identity and expression, level of experience,
nationality, personal appearance, race, religion, or sexual identity and
orientation.

### Our Standards

Examples of behavior that contributes to creating a positive environment
include:

* Using welcoming and inclusive language
* Being respectful of differing viewpoints and experiences
* Gracefully accepting constructive criticism
* Focusing on what is best for the community
* Showing empathy towards other community members

Examples of unacceptable behavior by participants include:

* The use of sexualized language or imagery and unwelcome sexual attention or
advances
* Trolling, insulting/derogatory comments, and personal or political attacks
* Public or private harassment
* Publishing others' private information, such as a physical or electronic
  address, without explicit permission
* Other conduct which could reasonably be considered inappropriate in a
  professional setting

### Our Responsibilities

Project maintainers are responsible for clarifying the standards of acceptable
behavior and are expected to take appropriate and fair corrective action in
response to any instances of unacceptable behavior.

Project maintainers have the right and responsibility to remove, edit, or
reject comments, commits, code, wiki edits, issues, and other contributions
that are not aligned to this Code of Conduct, or to ban temporarily or
permanently any contributor for other behaviors that they deem inappropriate,
threatening, offensive, or harmful.

### Scope

This Code of Conduct applies both within project spaces and in public spaces
when an individual is representing the project or its community. Examples of
representing a project or community include using an official project e-mail
address, posting via an official social media account, or acting as an appointed
representative at an online or offline event. Representation of a project may be
further defined and clarified by project maintainers.

### Enforcement

Instances of abusive, harassing, or otherwise unacceptable behavior may be
reported using the private contact in [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). All
complaints will be reviewed and investigated and will result in a response that
is deemed necessary and appropriate to the circumstances. The project team is
obligated to maintain confidentiality with regard to the reporter of an incident.
Further details of specific enforcement policies may be posted separately.

Project maintainers who do not follow or enforce the Code of Conduct in good
faith may face temporary or permanent repercussions as determined by other
members of the project's leadership.

### Attribution

This Code of Conduct is adapted from the [Contributor Covenant][homepage], version 1.4,
available at [http://contributor-covenant.org/version/1/4][version]

[homepage]: http://contributor-covenant.org
[version]: https://www.contributor-covenant.org/version/1/4/code-of-conduct/
