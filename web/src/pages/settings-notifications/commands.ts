// CLI commands the notifications screen shows (docs/design/05-ux.md §9, P-8).
// `notification set` and `notification test` are plan-apply commands with a
// JSON body (internal/client/cli: planNotificationSet, planNotificationTest);
// the apply step is `codename plan apply` (src/lib/cli.ts).
import { isUuid } from "@/lib/cli";

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
}

export const notificationCli = {
  list: (orgId: string | undefined) => `codename notification list --org ${id(orgId, "org-id")}`,
  show: (notification: string | undefined, orgId: string | undefined) =>
    `codename notification show ${id(notification, "notification-id")} --org-id ${id(orgId, "org-id")} -o json`,
  set: (orgId: string | undefined) =>
    `codename notification set --dry-run --from-stdin --org ${id(orgId, "org-id")} < notification.json`,
  test: (notification: string | undefined, orgId: string | undefined) =>
    `codename notification test ${id(notification, "notification-id")} --dry-run --from-stdin --org ${id(orgId, "org-id")} < test.json`,
};

/** The JSON body of `notification set`; event types look like example.codename.<area>.<event>. */
export function setBody(): string {
  return '{"name":"<name>","endpoint":"https://<host>/<path>","eventTypes":["example.codename.<event>"],"baseGeneration":<n>}';
}

/** The JSON body of `notification test`. */
export function testBody(): string {
  return '{"baseGeneration":<n>}';
}
