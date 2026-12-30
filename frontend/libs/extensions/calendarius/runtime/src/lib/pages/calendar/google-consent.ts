export interface GoogleStatus {
  id: string;
  email?: string;
  pending?: boolean;
  connected?: boolean;
  publishing?: boolean;
  otherSpaces?: number;
  reading?: boolean;
  cleaning?: boolean;
  problem?: string;
  lastSuccess?: string;
  happeningIDs?: string[];
  showTitle?: boolean;
}
export interface GoogleResult {
  status: GoogleStatus;
  authorizationURL?: string;
  redirectOrigin?: string;
}
export type GoogleAction =
  | "begin_publish"
  | "begin_read"
  | "finish"
  | "recover"
  | "publish"
  | "stop_publish"
  | "stop_read"
  | "retry"
  | "forget"
  | "disconnect"
  | "revoke_now";

export class CalendarConsent {
  private timer?: number;
  private listener?: (event: MessageEvent) => void;
  private popup?: Window | null;
  open() {
    this.close();
    this.popup = window.open(
      "about:blank",
      "_blank",
      "popup,width=560,height=680",
    );
    return !!this.popup;
  }
  wait(result: GoogleResult, finish: (state?: string, code?: string) => void) {
    const popup = this.popup;
    const url = new URL(result.authorizationURL || "about:blank");
    const state = url.searchParams.get("state");
    if (
      !popup ||
      popup.closed ||
      !state ||
      url.origin !== "https://accounts.google.com" ||
      !result.redirectOrigin
    ) {
      this.close();
      finish();
      return;
    }
    this.listener = (event) => {
      if (
        event.origin !== result.redirectOrigin ||
        event.source !== popup ||
        event.data?.type !== "sneat-calendar" ||
        event.data.state !== state
      )
        return;
      this.close();
      finish(
        state,
        typeof event.data.code === "string" ? event.data.code : undefined,
      );
    };
    window.addEventListener("message", this.listener);
    const expires = Date.now() + 600000;
    this.timer = window.setInterval(() => {
      if (popup.closed || Date.now() > expires) {
        this.close();
        finish();
      }
    }, 500);
    popup.location.replace(url.href);
  }
  close() {
    if (this.listener) window.removeEventListener("message", this.listener);
    if (this.timer !== undefined) window.clearInterval(this.timer);
    this.popup?.close();
    this.popup = undefined;
    this.listener = undefined;
    this.timer = undefined;
  }
}
