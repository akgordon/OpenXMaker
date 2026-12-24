export interface CameraStatus {
  cameraEnabled: boolean;
  cameraState: string;
  cameraActivation: number;
  cameraFrameGeneration: number;
}

export interface CameraFrameIdentity {
  activation: number;
  generation: number;
  hasData: boolean;
}

export interface ShownCamera {
  activation: number;
  generation: number;
}

export interface FrameDecision {
  accept: boolean;
  clear: boolean;
  createURL: boolean;
  label: string;
}

export function cameraStateLabel(state: string) {
  switch (state) {
    case "disabled":
      return "Disabled";
    case "connecting":
      return "Connecting";
    case "live":
      return "Live";
    case "stale":
      return "Stale";
    case "unavailable":
      return "Unavailable";
    default:
      return "Disconnected";
  }
}

export function shouldRequestFrame(view: CameraStatus, shown: ShownCamera, inFlight: boolean) {
  if (inFlight || !view.cameraEnabled || view.cameraActivation === 0 || view.cameraFrameGeneration === 0) {
    return false;
  }
  return view.cameraActivation !== shown.activation || view.cameraFrameGeneration !== shown.generation;
}

export function decideFrame(latest: CameraStatus, frame: CameraFrameIdentity, shown: ShownCamera): FrameDecision {
  const label = cameraStateLabel(latest.cameraState);
  if (!latest.cameraEnabled) {
    return { accept: false, clear: true, createURL: false, label };
  }
  if (latest.cameraActivation !== frame.activation || !frame.hasData || frame.generation === 0) {
    return { accept: false, clear: false, createURL: false, label };
  }
  if (latest.cameraFrameGeneration > 0 && frame.generation < latest.cameraFrameGeneration) {
    return { accept: false, clear: false, createURL: false, label };
  }
  if (shown.activation === frame.activation && frame.generation < shown.generation) {
    return { accept: false, clear: false, createURL: false, label };
  }
  const same = shown.activation === frame.activation && shown.generation === frame.generation;
  return {
    accept: true,
    clear: false,
    createURL: !same,
    label: latest.cameraState === "live" ? "Live" : label,
  };
}
