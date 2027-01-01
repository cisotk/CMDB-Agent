# Security

Please report problems privately, with GitHub's **Report a vulnerability** button in the Security tab of this repository. Don't open a public issue.

Tell us the version (`cmdb-agent --version`), what you did and what happened.

These would be serious, and we want to hear about them:

- a way for CISOTK, or somebody pretending to be CISOTK, to make the agent do anything but send its facts again
- anything sent that `facts.go` doesn't list, or a part sent although it is switched off
- a way for an ordinary user of the machine to read the token or the settings
- a way for an ordinary user to have the agent, or its installer, run something with more rights
