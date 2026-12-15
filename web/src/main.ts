import "@fontsource/figtree/400.css";
import "@fontsource/figtree/600.css";
import "@fontsource/figtree/700.css";
import "@fontsource/jetbrains-mono/400.css";
import { mount } from "svelte";
import App from "./App.svelte";
import { hub } from "./lib/hub.svelte";
import "./lib/tokens.css";

const target = document.getElementById("app");
if (!target) throw new Error("#app element missing");

void hub.start();
mount(App, { target });
