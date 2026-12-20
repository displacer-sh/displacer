/**
 * The UI's entry point: loads the global stylesheets and mounts the shell.
 *
 * @module
 */
import { mount } from "svelte";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/frame.css";
import "./styles/components.css";
import "./styles/team.css";
import "./styles/overview.css";
import "./styles/search.css";
import "./styles/map.css";
import "./styles/square.css";
import App from "./App.svelte";

const target = document.getElementById("app");
if (!target) throw new Error("no #app to mount on");
mount(App, { target });
