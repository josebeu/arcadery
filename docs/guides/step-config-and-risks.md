# Walkthrough: Step Config, Skill Audit & Start Risk Warnings

Customize skills, guardrails, and review policies per project in **Delivery** without modifying any original `SKILL.md` file, review before/after diffs before saving, and acknowledge Start risk warnings explicitly.

![Step configuration, Skill Audit, and Start Risk Warnings walkthrough](../media/step-config-and-risks.webp)

## Step 1: Inspect Delivery & Experimental Skill Audit Badges

Switch a project header to **Delivery** to see all 7 gated stages (`Plan` through `Retro`). Each step card displays its active skill and an experimental **Skill Audit** badge (hover for plain-English findings).

![Delivery stage diagram with Skill Audit badges](../media/showcase-delivery.png)

## Step 2: Configure a Step & Review the Confirmation Diff

Click any step card (such as **Review**) to open **Step Configuration**:

- Choose a **Project**, **Global**, or **Arcadery** skill, optional companion skills, guardrails, model/effort, MCP policy, `freshReviewer`, `maxRounds`, and storage scope (**Repo** `<repo>/.arcadery.json` vs **Local**).
- Or click **Discuss with Pan** for a guided setup interview.
- Clicking **Save** opens a **Before & After Confirmation** view showing exact key diffs, target path, git tracking status, and any introduced risks before writing atomically.

![Step Configuration confirmation diff](../media/step-config-confirm.png)

## Step 3: Acknowledge Start Risk Warnings

If you press **Start** while any step carries an unacknowledged high-risk override (for example, disabling `freshReviewer`), Arcadery opens the **Start Risk Warning** dialog. Tick each risk checkbox to proceed; acknowledgments are keyed to the step's config hash and re-arm automatically whenever that step changes.

![Start Risk Warning modal](../media/start-risk-warning.png)

## Next Steps

- Read full configuration precedence and audit details in [Delivery & Step Configuration](../manual/delivery-and-steps.md).
