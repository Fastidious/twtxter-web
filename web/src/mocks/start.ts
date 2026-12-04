import { handlers } from "./handlers";

// Starts the mock API in the browser: the same contract as the Go server.
export async function startMocks() {
  const { network } = await import("virtual:msw");
  network.configure({ handlers });
  await network.enable();
}
