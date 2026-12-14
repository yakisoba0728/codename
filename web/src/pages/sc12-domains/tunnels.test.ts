import { describe, expect, it } from "vitest";
import { canRotate, connectorState, isRotating, sortTunnels } from "./tunnels";
import { tunnelWith } from "../../../test/fixtures";

describe("tunnel helpers", () => {
  it("orders failed and disconnected tunnels first, deleted last", () => {
    const rows = sortTunnels([
      tunnelWith("1", "b-ok", "Connected"),
      tunnelWith("2", "z-gone", "Deleted"),
      tunnelWith("3", "c-down", "Disconnected"),
      tunnelWith("4", "a-ok", "Connected"),
      tunnelWith("5", "d-rot", "Rotating"),
      tunnelWith("6", "e-fail", "Failed"),
    ]);
    expect(rows.map((t) => t.metadata.name)).toEqual(["e-fail", "c-down", "d-rot", "a-ok", "b-ok", "z-gone"]);
  });

  it("reads the connector count against the phase", () => {
    expect(connectorState(tunnelWith("1", "t", "Connected", { connectorCount: 2 }))).toBe("connected");
    expect(connectorState(tunnelWith("1", "t", "Connected", { connectorCount: 0 }))).toBe("none");
    expect(connectorState(tunnelWith("1", "t", "Connected"))).toBe("none");
    expect(connectorState(tunnelWith("1", "t", "Rotating", { connectorCount: 3 }))).toBe("partial");
    expect(connectorState(tunnelWith("1", "t", "Provisioning"))).toBe("waiting");
    expect(connectorState(tunnelWith("1", "t", "Deleted", { connectorCount: 1 }))).toBe("stopped");
  });

  it("knows rotation and what can be rotated", () => {
    expect(isRotating(tunnelWith("1", "t", "Rotating"))).toBe(true);
    expect(isRotating(tunnelWith("1", "t", "Connected"))).toBe(false);
    expect(canRotate(tunnelWith("1", "t", "Connected"))).toBe(true);
    expect(canRotate(tunnelWith("1", "t", "Deleted"))).toBe(false);
  });
});
