import { Centrifuge } from "centrifuge";

const endpoint = new URL("/ws", window.location.href);

endpoint.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";

export const realtime = new Centrifuge(endpoint.toString());
