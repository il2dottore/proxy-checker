import type { components } from "@/lib/api/schema";

type Schemas = components["schemas"];

export type ResultRow = Schemas["ResultLine"];
export type Progress = Schemas["ProgressLine"];
export type Reset = Schemas["ResetLine"];
export type Heartbeat = Schemas["HeartbeatLine"];
export type Done = Schemas["DoneLine"];
export type Line = Progress | ResultRow | Reset | Heartbeat | Done;

export type ProtocolName = "http" | "https" | "socks4" | "socks5";

/** The protocol result a row is presented by, or undefined for dead rows. */
export function displayedProtocol(row: ResultRow) {
  return row.displayProtocol ? row.protocols[row.displayProtocol] : undefined;
}

/** Country of the displayed protocol, falling back to the row's own geo. */
export function displayedGeo(row: ResultRow) {
  return displayedProtocol(row)?.geo ?? row.geo;
}

/** IP type of the displayed protocol, falling back to the row's own type. */
export function displayedIpType(row: ResultRow) {
  return displayedProtocol(row)?.ipType ?? row.ipType;
}
