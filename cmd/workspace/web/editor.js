// Highlighting and manual completion share the same vocabulary.
const mdbWords = new Set(
  `
  FROM METAGRAPH MATCH WHERE FRAGMENT MEMBER OCCURRENCE ENTITIES IN OF HIERARCHY AS NODE EDGE
  WITH DEPTH RETURN LIMIT OFFSET ORDER ASC DESC BY CONTAINING DIRECTLY TRANSITIVELY NESTED
  EXPLAIN ANALYZE PROFILE OPTIONAL UNION ALL INTERSECT EXCEPT UNWIND CALL DISTINCT GROUP HAVING
  COUNT SUM MIN MAX AVG COLLECT SCALAR CASE WHEN THEN ELSE END IS NULL NOT MISSING EXISTS AND OR TRUE FALSE
  LIKE REGEX BETWEEN CONTAINS STARTS ENDS WALK ACYCLIC TRAIL CYCLE SHORTEST PATH PATHS EACH WEIGHT
  WRITE FOR LET CREATE UPDATE SET ADD TO REMOVE DELETE CASCADE MERGE KEY COPY MOVE REWIRE IF
  DOMAIN DOMAINS AVAILABLE CURRENT USER USERS ROLE ROLES GRANT GRANTS REVOKE POLICY POLICIES EXPOSE UNEXPOSE EXPOSED OWNED ACCESS USAGE PRIVILEGES ALTER SERVICE ACCOUNT LOGIN LOGOUT READ EXPOSURES INCOMING
  SHOW DROP TYPE TYPES EXPLICIT CONSTRAINT CONSTRAINTS FUNCTION FUNCTIONS SCHEMA VIEW VIEWS PROPERTIES
  REQUIRE CHECK UNIQUE MEMBERS FRAGMENT_BY_ID FRAGMENT_OCCURRENCES TYPEOF FRAGMENT_CHAIN SUBGRAPH
  HAS_FRAGMENT_CYCLE FRAGMENT_CYCLE COMMON_ANCESTORS MEMBER_UNION MEMBER_INTERSECTION
  MEMBER_DIFFERENCE MEMBER_SYMMETRIC_DIFFERENCE IS_SUBSET SAME_MEMBERS OVERLAPS
  BOUNDARY_EDGES INCOMING_EDGES OUTGOING_EDGES SIZE LENGTH ANY NONE SINGLE FILTER MAP REDUCE
  FLATTEN LIST_DISTINCT EXACTLY SUBSET INTERSECTS PATTERN
`
    .trim()
    .split(/\s+/)
    .sort(),
);

// Scan the raw query so escapes in quoted literals and // inside strings
// stay intact. Escape every slice before adding markup to the overlay.
const mdbTokens = />>|<<|\/\/[^\r\n]*|'(?:\\[^\n\r]|[^\\'\r\n])*'?|[$.]?[a-zA-Z_]\w*/g;
function queryMarkup(text, escape) {
  let html = "",
    start = 0;
  for (const match of text.matchAll(mdbTokens)) {
    const word = match[0];
    html += escape(text.slice(start, match.index));
    const literal = word.startsWith("'") || word.startsWith("//");
    const tag = literal ? "i" : mdbWords.has(word.toUpperCase()) || word === ">>" || word === "<<" ? "b" : "";
    html += tag ? `<${tag}>${escape(word)}</${tag}>` : escape(word);
    start = match.index + word.length;
  }
  return html + escape(text.slice(start));
}

function supportsNesting(version) {
  const [major, minor] = String(version).split(".").map(Number);
  return major > 0 || (major === 0 && minor >= 13);
}

function querySuggestions(text, cursor, nesting = true) {
  let prefix = "",
    start = cursor,
    end = cursor;
  for (const match of text.matchAll(mdbTokens)) {
    if (match.index >= cursor) break;
    const word = match[0];
    if (match.index + word.length < cursor) continue;
    if (!/^[a-zA-Z_]/.test(word)) return null;
    start = match.index;
    end = start + word.length;
    prefix = text.slice(start, cursor).toUpperCase();
  }
  if (start && /[.$]/.test(text[start - 1])) return null;
  const before = text.slice(0, start);
  if (
    /\bFROM\s+TYPE\s*\(\s*$/i.test(before) ||
    /\bOF\s+TYPE\s+(?:\w+\s*,\s*)*$/i.test(before) ||
    /\b(?:IS(?:\s+NOT)?|DROP|ADD(?:\s+IF\s+NOT\s+EXISTS)?|REMOVE(?:\s+IF\s+EXISTS)?)\s+TYPE\s+$/i.test(
      before,
    ) ||
    /(?:\(\s*\w+|\[\s*\w*)\s*:\s*$/.test(before)
  ) {
    return { typePrefix: prefix, start, end };
  }
  if (nesting && !prefix && /(?:\)|\])\s*$/.test(before) && /\b(?:MATCH|MOVE|ADD|REMOVE)\b[^;]*$/i.test(before)) {
    return { words: [">>", "<<", ...mdbWords], start, end };
  }
  let candidates = mdbWords;
  if (/\bCREATE\s+TYPE\s+\w+\s+ON\s+(?:NODE|EDGE)\s+$/i.test(before)) candidates = ["AS", "EXPLICIT"];
  else if (/\bCREATE\s+(?:NODE|EDGE)\s+OF\s+$/i.test(before)) candidates = ["TYPE"];
  const words = [...candidates].filter((word) => word.startsWith(prefix));
  return words.length ? { words, start, end } : null;
}

function enableQueryCompletion(input, menu, loadTypes, nesting = () => true) {
  let options, selected;
  function close() {
    options = undefined;
    menu.hidden = true;
    input.removeAttribute("aria-activedescendant");
  }
  function selectWord(index) {
    if (selected !== undefined) menu.children[selected].ariaSelected = "false";
    selected = (index + options.words.length) % options.words.length;
    const item = menu.children[selected];
    item.ariaSelected = "true";
    input.setAttribute("aria-activedescendant", item.id);
    item.scrollIntoView({ block: "nearest" });
  }
  function insert(index) {
    input.setRangeText(options.words[index], options.start, options.end, "end");
    input.dispatchEvent(new Event("input"));
  }
  async function open() {
    close();
    if (input.selectionStart !== input.selectionEnd) return;
    options = querySuggestions(input.value, input.selectionStart, nesting());
    const prefix = input.value.slice(0, input.selectionStart);
    const field = prefix.match(/\b([A-Za-z_]\w*)\.(\w*)$/);
    if (
      !options &&
      field &&
      ![...prefix.matchAll(mdbTokens)].some(
        (m) => (m[0].startsWith("'") || m[0].startsWith("//")) && m.index + m[0].length === prefix.length,
      )
    ) {
      options = {
        typePrefix: field[2].toUpperCase(),
        start: prefix.length - field[2].length,
        end: prefix.length,
        field: field[1],
      };
    }
    if (!options) return;
    if (options.typePrefix !== undefined) {
      if (!loadTypes) return;
      const request = options;
      let names;
      try {
        names = await loadTypes(request.field);
      } catch {
        return;
      }
      // Discard a delayed catalog response if the user moved on.
      if (request !== options) return;
      options.words = names
        .filter(
          (name) =>
            typeof name === "string" &&
            /^[a-zA-Z_]\w*(?:\.[a-zA-Z_]\w*)?$/.test(name) &&
            name.toUpperCase().startsWith(options.typePrefix),
        )
        .sort();
      if (!options.words.length) return;
    }
    if (options.words.length === 1) return insert(0);
    menu.replaceChildren(
      ...options.words.map((word, i) => {
        const item = menu.ownerDocument.createElement("li");
        item.id = "mdb-completion-" + i;
        item.setAttribute("role", "option");
        item.textContent = word;
        item.onmousedown = (event) => event.preventDefault();
        item.onclick = () => insert(i);
        return item;
      }),
    );
    selected = undefined;
    menu.hidden = false;
    selectWord(0);
  }
  for (const event of ["input", "blur", "mousedown"]) input.addEventListener(event, close);
  input.addEventListener("keydown", (event) => {
    if (event.isComposing) return close();
    if (event.ctrlKey && event.code === "Space") {
      event.preventDefault();
      return open();
    }
    if (menu.hidden) return close();
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      selectWord(selected + (event.key === "ArrowDown" ? 1 : -1));
    } else if (event.key === "Enter" && !event.ctrlKey && !event.metaKey) {
      event.preventDefault();
      insert(selected);
    } else close();
  });
}

if (typeof module !== "undefined") module.exports = { supportsNesting, queryMarkup, querySuggestions, enableQueryCompletion };
