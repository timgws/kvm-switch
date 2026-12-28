"use strict";
const $ = selector => document.querySelector(selector);
const edges = ["Top", "Left", "Right", "Bottom"];
let revision, reviewed, saving = false;
let original, drivers, machines, current, edge, dirty, download;
const machine = () => machines[current];
const steps = () => machine()[edge];
const matrix = action => drivers.find(d => d.ShortName === action.Driver)?.Type === "blustream";

function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = text;
    if (className) node.className = className;
    return node;
}

function changed() {
    dirty = true;
    $("#message").textContent = "";
}

function reset() {
    $("#board").scrollTo(0, 0);
    machines = structuredClone(original);
    for (const item of machines) {
        for (const side of edges) item[side] ??= [];
    }
    current = 0;
    edge = edges.find(side => machine()?.[side].length) || "Right";
    dirty = false;
    $("#message").textContent = "";
    render();
}

// Keep automatic positions out of the exported layout until the first move.
const cellWidth = 272, cellHeight = 216;
const directions = {Left:[-1,0], Right:[1,0], Top:[0,-1], Bottom:[0,1]};
let positions;

function arrange() {
    const occupied = new Set();
    positions = machines.map(({Position:p}) => {
        if (!p || occupied.has(p.X + "," + p.Y)) return null;
        occupied.add(p.X + "," + p.Y);
        return p;
    });
    let slot = 0;
    for (let i = 0; i < positions.length; i++) {
        if (positions[i]) continue;
        while (occupied.has(slot % 2 + "," + Math.floor(slot / 2))) slot++;
        positions[i] = {X:slot % 2, Y:Math.floor(slot / 2)};
        slot++;
    }
}

function at(X, Y) {
    return positions.findIndex(p => p.X === X && p.Y === Y);
}

function move(index, X, Y) {
    const target = at(X, Y);
    if (target === index || X < 0 || Y < 0 || X > 65535 || Y > 65535) return;
    if (target >= 0) positions[target] = positions[index];
    positions[index] = {X,Y};
    machines.forEach((item, i) => item.Position = positions[i]);
    changed();
    renderCards();
    const handle = $("#machines").children[index].querySelector(".screen");
    handle.focus({preventScroll:true});
    handle.parentElement.scrollIntoView({block:"nearest", inline:"nearest"});
}

function enableMove(card, handle, index) {
    const {X,Y} = positions[index];
    card.style.left = X * cellWidth + 5 + "px";
    card.style.top = Y * cellHeight + 5 + "px";
    card.style.width = cellWidth - 10 + "px";
    card.style.height = cellHeight - 10 + "px";
    handle.tabIndex = 0;
    handle.setAttribute("role", "group");
    handle.setAttribute("aria-label", "Move " + handle.textContent + " with arrow keys, column " + (X+1) + ", row " + (Y+1));
    handle.onkeydown = event => {
        const side = {ArrowLeft:"Left", ArrowRight:"Right", ArrowUp:"Top", ArrowDown:"Bottom"}[event.key];
        const delta = directions[side];
        if (!delta) return;
        event.preventDefault();
        move(index, X + delta[0], Y + delta[1]);
    };
    handle.onpointerdown = event => {
        if (!event.isPrimary || event.button !== 0) return;
        handle.setPointerCapture(event.pointerId);
        const board = $("#board");
        const startX = event.clientX + board.scrollLeft;
        const startY = event.clientY + board.scrollTop;
        let dx = 0, dy = 0;
        handle.onpointermove = e => {
            if (e.pointerId !== event.pointerId) return;
            const rect = board.getBoundingClientRect();
            board.scrollBy(e.clientX < rect.left+24 ? -12 : e.clientX > rect.right-24 ? 12 : 0,
                           e.clientY < rect.top+24 ? -12 : e.clientY > rect.bottom-24 ? 12 : 0);
            dx = e.clientX + board.scrollLeft - startX;
            dy = e.clientY + board.scrollTop - startY;
            card.classList.add("dragging");
            card.style.transform = "translate(" + dx + "px," + dy + "px)";
        };
        handle.onlostpointercapture = e => {
            if (e.pointerId !== event.pointerId) return;
            card.classList.remove("dragging");
            card.style.transform = "";
            handle.onpointermove = handle.onpointerup = null;
        };
        handle.onpointerup = e => {
            if (e.pointerId === event.pointerId) move(index, X + Math.round(dx/cellWidth), Y + Math.round(dy/cellHeight));
        };
    };
}

function renderCards() {
    arrange();
    const cards = $("#machines");
    cards.replaceChildren();
    cards.style.width = machines.length ? (Math.max(...positions.map(p => p.X)) + 2) * cellWidth + "px" : "";
    cards.style.height = machines.length ? (Math.max(...positions.map(p => p.Y)) + 2) * cellHeight + "px" : "";
    if (machine()) {
        const {X,Y} = positions[current];
        const [dx,dy] = directions[edge];
        const neighbor = machines[at(X+dx,Y+dy)];
        $("#neighbor").textContent = neighbor ? "Adjacent machine: " + (neighbor.Name || "Unnamed machine") : "";
    }
    machines.forEach((item, index) => {
        const card = element("div", undefined, "machine" + (index === current ? " selected" : ""));
        const name = item.Name || "Unnamed machine";
        for (const side of edges) {
            if (side === "Right") card.append(element("div", name, "screen"));
            const button = element("button", side, side.toLowerCase());
            const count = item[side].length;
            button.classList.toggle("used", count > 0);
            button.setAttribute("aria-label", name + ", " + side + " edge, actions " + count);
            button.setAttribute("aria-pressed", index === current && side === edge);
            button.onclick = () => {
                current = index;
                edge = side;
                render();
                if (matchMedia("(max-width:850px)").matches) $("aside").scrollIntoView();
                else $('[aria-pressed="true"]').focus();
            };
            card.append(button);
        }
        enableMove(card, card.querySelector(".screen"), index);
        cards.append(card);
    });
    if (!machines.length) cards.append(element("p", "Add your first machine to configure its edges."));
}

function summary() {
    const list = element("ol");
    for (const a of steps()) {
        const [first, second] = a.Action.split("-");
        const description = matrix(a)
            ? "Route input " + (second || "?") + " to output " + (first || "?")
            : "Switch to port " + (first || "?");
        list.append(element("li", a.Driver + " — " + description));
    }
    $("#summary").replaceChildren(list.children.length ? list : "No actions on this edge.");
}

function makeStep(action, index) {
    const row = element("div", undefined, "step");
    const bar = element("div", undefined, "bar");
    bar.append(element("strong", "Step " + (index + 1)));
    for (const [delta, title, icon] of [[-1,"Move up","↑"], [1,"Move down","↓"], [0,"Delete","Delete"]]) {
        const button = element("button", icon);
        button.setAttribute("aria-label", title + " step " + (index + 1));
        button.disabled = !steps()[index + delta];
        button.onclick = () => {
            steps().splice(index, 1);
            if (delta) steps().splice(index + delta, 0, action);
            changed();
            render();
        };
        bar.append(button);
    }
    const select = element("select");
    select.setAttribute("aria-label", "Driver for step " + (index + 1));
    for (const d of drivers) {
        select.add(new Option(d.ShortName + (d.Type === "blustream" ? " · Matrix" : " · KVM"), d.ShortName));
    }
    select.value = action.Driver;
    select.onchange = () => {
        action.Driver = select.value;
        action.Action = matrix(action) ? "01-01" : "1";
        changed();
        render();
    };
    const ports = element("div", undefined, "ports");
    const values = action.Action.split("-");
    const labels = matrix(action) ? ["Output", "Input"] : ["KVM port"];
    labels.forEach((label, i) => {
        const field = element("label", label);
        const input = element("input");
        input.inputMode = "numeric";
        input.value = values[i] ?? "";
        input.oninput = () => {
            values[i] = matrix(action) && /^[1-9]$/.test(input.value) ? "0" + input.value : input.value;
            action.Action = values.join("-");
            changed();
            summary();
        };
        input.onblur = () => { input.value = values[i] ?? ""; };
        field.append(input);
        ports.append(field);
    });
    row.append(bar, select, ports);
    return row;
}

function render() {
    renderCards();
    $("aside").hidden = !machine();
    $("#preview").disabled = !machine();
    if (!machine()) return;
    $("#name").value = machine().Name;
    $("#edge").textContent = edge + " edge";
    $("#steps").replaceChildren(...steps().map(makeStep));
    $("#append").disabled = !drivers.length;
    summary();
}

$("#name").oninput = event => {
    machine().Name = event.target.value;
    changed();
    renderCards();
};
$("#add").onclick = () => {
    current = machines.length;
    machines.push({Name:"", Left:[], Right:[], Top:[], Bottom:[]});
    edge = "Right";
    changed();
    render();
    $(".machine.selected").scrollIntoView({block:"nearest", inline:"nearest"});
    $("#name").focus();
};
$("#remove").onclick = () => {
    if (!confirm("Remove this machine and all its actions from the draft?")) return;
    machines.splice(current, 1);
    current = Math.max(0, current - 1);
    changed();
    render();
};
$("#append").onclick = () => {
    const d = drivers[0];
    steps().push({Driver:d.ShortName, Action:d.Type === "blustream" ? "01-01" : "1"});
    changed();
    render();
    $(".step:last-child select").focus();
};
$("#reset").onclick = () => {
    if (!dirty || confirm("Discard your edits and restore the original layout?")) reset();
};
window.onbeforeunload = event => {
    if (dirty) {
        event.preventDefault();
        event.returnValue = true;
    }
};
$("#back").onclick = () => $("dialog").close();
$("dialog").oncancel = event => {
    if (saving) event.preventDefault();
};
$("dialog").onclose = () => {
    $("#token").value = "";
    $("#saveError").textContent = "";
    URL.revokeObjectURL(download);
};
$("#save").onclick = async () => {
    if (saving) return;
    if (!$("#token").value) {
        $("#saveError").textContent = "Enter the editor token to confirm.";
        $("#token").focus();
        return;
    }
    saving = true;
    $("#back").disabled = $("#save").disabled = true;
    $("#saveError").textContent = "Saving…";
    try {
        const response = await fetch("save", {
            method:"POST", redirect:"error",
            headers:{"Content-Type":"application/json", "If-Match":revision,
                     Authorization:"Bearer " + $("#token").value},
            body:reviewed
        });
        if (!response.ok) throw Error(await response.text());
        revision = (await response.json()).Revision;
        original = JSON.parse(reviewed).Computers;
        dirty = false;
        $("dialog").close();
        $("#message").textContent = "Layout saved and active. The previous configuration is in the .bak file.";
    } catch (error) {
        $("#saveError").textContent = error.message;
    } finally {
        $("#token").value = "";
        saving = false;
        $("#back").disabled = $("#save").disabled = false;
    }
};
$("#preview").onclick = async () => {
    const body = JSON.stringify({Computers:machines});
    $("#preview").disabled = true;
    try {
        const response = await fetch("export", {method:"POST", headers:{"Content-Type":"application/json"}, body});
        const text = await response.text();
        if (body !== JSON.stringify({Computers:machines})) throw Error("Draft changed. Preview again.");
        if (!response.ok) throw Error(text);
        $("#message").textContent = "";
        reviewed = body;
        $("pre").textContent = text;
        download = URL.createObjectURL(new Blob([text], {type:"text/plain;charset=utf-8"}));
        $("dialog a").href = download;
        $("dialog").showModal();
    } catch (error) {
        $("#message").textContent = error.message;
        $("#message").scrollIntoView();
    } finally {
        $("#preview").disabled = !machine();
    }
};

async function load() {
    try {
        const response = await fetch("data");
        if (!response.ok) throw Error(response.statusText);
        const data = await response.json();
        revision = data.Revision;
        $("#confirm").hidden = $("#save").hidden = !data.CanSave;
        $("#manual").hidden = !!data.CanSave;
        drivers = data.Drivers;
        original = data.Layout?.Computers ?? [];
        reset();
        $("#reset").disabled = false;
        $(".workspace").hidden = false;
    } catch (error) {
        $("#message").textContent = "Could not load machines. Reload to retry. " + error.message;
    }
}
load();
