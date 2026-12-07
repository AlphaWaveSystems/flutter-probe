// Public entry of the device view component. No Wails or VS Code imports.
export { mountDeviceView } from "./view.ts";
export type { DevicePick, DeviceViewHandle, DeviceViewOptions } from "./view.ts";
export type {
  Caps,
  ClientMessage,
  Config,
  DecodedFrame,
  DeviceInfo,
  DeviceNode,
  FrameHeader,
  ServerMessage,
  Status,
  StatusState,
} from "./protocol.ts";
export { selectorFor, quoteString, scopeFor } from "./selector.ts";
