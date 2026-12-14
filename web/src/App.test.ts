import { render, screen } from "@testing-library/svelte";
import { describe, expect, it } from "vitest";
import App from "./App.svelte";

describe("App (M0 placeholder)", () => {
  it("renders the documented empty-stage copy", () => {
    render(App);
    expect(screen.getByText("soloist-hub")).toBeTruthy();
    expect(
      screen.getByText(
        "The stage is empty. Start something from any Spotify app.",
      ),
    ).toBeTruthy();
  });
});
