/**
 * Minimal EventSource stand-in for jsdom, which has none. Tests drive it with emit().
 */
type Listener = (event: MessageEvent<string> | Event) => void;

export class FakeEventSource {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  static instances: FakeEventSource[] = [];

  readonly url: string;
  readyState = FakeEventSource.CONNECTING;
  private listeners = new Map<string, Listener[]>();

  constructor(url: string) {
    this.url = url;
    FakeEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: Listener): void {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }

  removeEventListener(type: string, listener: Listener): void {
    this.listeners.set(type, (this.listeners.get(type) ?? []).filter((l) => l !== listener));
  }

  close(): void {
    this.readyState = FakeEventSource.CLOSED;
  }

  /** Delivers a named event with a JSON payload. */
  emit(type: string, payload: unknown): void {
    const event = new MessageEvent(type, { data: JSON.stringify(payload) });
    this.listeners.get(type)?.forEach((listener) => listener(event));
  }

  /** Simulates the connection opening (again). */
  open(): void {
    this.readyState = FakeEventSource.OPEN;
    this.listeners.get("open")?.forEach((listener) => listener(new Event("open")));
  }

  /** Simulates a connection error; `closed` mimics a non-retrying failure such as 401. */
  fail(closed: boolean): void {
    this.readyState = closed ? FakeEventSource.CLOSED : FakeEventSource.CONNECTING;
    this.listeners.get("error")?.forEach((listener) => listener(new Event("error")));
  }

  static latest(): FakeEventSource {
    const instance = FakeEventSource.instances.at(-1);
    if (!instance) {
      throw new Error("No EventSource was created");
    }
    return instance;
  }
}
