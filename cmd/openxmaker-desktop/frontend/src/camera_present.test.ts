import assert from "node:assert/strict";
import test from "node:test";
import { decideFrame, shouldRequestFrame, type CameraFrameIdentity, type CameraStatus, type ShownCamera } from "./camera_present.ts";

const live: CameraStatus = {
  cameraEnabled: true,
  cameraState: "live",
  cameraActivation: 2,
  cameraFrameGeneration: 4,
};

const shown: ShownCamera = { activation: 0, generation: 0 };

function frame(overrides: Partial<CameraFrameIdentity> = {}): CameraFrameIdentity {
  return { activation: 2, generation: 4, hasData: true, ...overrides };
}

test("stale status takes precedence over an earlier live frame", () => {
  const decision = decideFrame({ ...live, cameraState: "stale" }, frame(), shown);
  assert.equal(decision.accept, true);
  assert.equal(decision.label, "Stale");
  assert.equal(decision.label === "Live", false);
});

test("delayed frame after disable does not restore the image", () => {
  const decision = decideFrame({ ...live, cameraEnabled: false, cameraState: "disabled" }, frame(), { activation: 2, generation: 4 });
  assert.equal(decision.accept, false);
  assert.equal(decision.clear, true);
  assert.equal(decision.createURL, false);
});

test("delayed frame after re-enable is rejected", () => {
  const decision = decideFrame({ ...live, cameraActivation: 5, cameraFrameGeneration: 1, cameraState: "connecting" }, frame({ activation: 2, generation: 4 }), shown);
  assert.equal(decision.accept, false);
  assert.equal(decision.clear, false);
  assert.equal(decision.createURL, false);
});

test("unchanged frames do not create another object URL", () => {
  const current = { activation: 2, generation: 4 };
  const decision = decideFrame(live, frame(), current);
  assert.equal(decision.accept, true);
  assert.equal(decision.createURL, false);
  assert.equal(shouldRequestFrame(live, current, false), false);
});

test("disabled camera does not request a frame", () => {
  assert.equal(shouldRequestFrame({ ...live, cameraEnabled: false, cameraState: "disabled" }, shown, false), false);
});

test("a changed frame requests once and is not requested while one fetch is in flight", () => {
  assert.equal(shouldRequestFrame(live, shown, false), true);
  assert.equal(shouldRequestFrame(live, shown, true), false);
});

test("an older frame cannot override a newer rendered camera state", () => {
  const current = { activation: 2, generation: 5 };
  const decision = decideFrame({ ...live, cameraFrameGeneration: 5 }, frame({ generation: 4 }), current);
  assert.equal(decision.accept, false);
  assert.equal(decision.createURL, false);
  assert.equal(decision.label, "Live");
});
