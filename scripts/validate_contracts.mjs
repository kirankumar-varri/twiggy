import fs from "fs";
import path from "path";

const dir = "contracts/mcp";
const files = fs.readdirSync(dir).filter((f) => f.endsWith(".json")).sort();
if (files.length !== 8) {
  console.error(`Expected exactly 8 MCP tool contract files, found ${files.length}`);
  process.exit(1);
}

function validate(schema, value, loc = "$") {
  const errs = [];
  if (!schema || typeof schema !== "object") return errs;

  if (schema.enum && !schema.enum.includes(value)) {
    errs.push(`${loc}: value ${JSON.stringify(value)} not in enum ${JSON.stringify(schema.enum)}`);
    return errs;
  }

  const t = schema.type;
  const types = Array.isArray(t) ? t : t ? [t] : [];
  if (types.length > 0) {
    const actual =
      value === null ? "null" : Array.isArray(value) ? "array" : typeof value === "number" && Number.isInteger(value) ? "integer" : typeof value;
    const match = types.some((exp) => exp === actual || (exp === "number" && actual === "integer"));
    if (!match) {
      errs.push(`${loc}: expected ${types.join("|")}, got ${actual}`);
      return errs;
    }
  }

  if (value === null) return errs;

  if (typeof value === "number") {
    if (schema.minimum !== undefined && value < schema.minimum) errs.push(`${loc}: ${value} < minimum ${schema.minimum}`);
    if (schema.maximum !== undefined && value > schema.maximum) errs.push(`${loc}: ${value} > maximum ${schema.maximum}`);
  }
  if (typeof value === "string") {
    if (schema.minLength !== undefined && value.length < schema.minLength) errs.push(`${loc}: len ${value.length} < minLength ${schema.minLength}`);
    if (schema.maxLength !== undefined && value.length > schema.maxLength) errs.push(`${loc}: len ${value.length} > maxLength ${schema.maxLength}`);
  }
  if (Array.isArray(value)) {
    if (schema.maxItems !== undefined && value.length > schema.maxItems) errs.push(`${loc}: items ${value.length} > maxItems ${schema.maxItems}`);
    if (schema.items) {
      value.forEach((item, i) => errs.push(...validate(schema.items, item, `${loc}[${i}]`)));
    }
  }
  if (typeof value === "object" && !Array.isArray(value)) {
    if (schema.required) {
      for (const req of schema.required) {
        if (!(req in value)) errs.push(`${loc}: missing required property "${req}"`);
      }
    }
    if (schema.properties) {
      for (const [k, v] of Object.entries(value)) {
        if (k in schema.properties) {
          errs.push(...validate(schema.properties[k], v, `${loc}.${k}`));
        } else if (schema.additionalProperties === false) {
          errs.push(`${loc}: unexpected property "${k}"`);
        }
      }
    }
  }
  return errs;
}

let totalErrors = 0;
const expectedTools = new Set([
  "search_restaurants",
  "get_menu",
  "add_to_cart",
  "view_cart",
  "preview_order",
  "place_order",
  "track_order",
  "cancel_order",
]);

for (const file of files) {
  const full = path.join(dir, file);
  const c = JSON.parse(fs.readFileSync(full, "utf8"));
  if (!expectedTools.has(c.name)) {
    console.error(`${file}: unexpected tool name ${c.name}`);
    totalErrors++;
  }
  expectedTools.delete(c.name);

  for (const key of ["name", "description", "annotations", "inputSchema", "outputSchema", "errorSchema", "examples"]) {
    if (!(key in c)) {
      console.error(`${file}: missing top-level field "${key}"`);
      totalErrors++;
    }
  }
  const ex = c.examples || {};
  if (!ex.input || !ex.output || !Array.isArray(ex.errors) || ex.errors.length === 0) {
    console.error(`${file}: examples must contain input, output, and non-empty errors[]`);
    totalErrors++;
    continue;
  }
  for (const e of validate(c.inputSchema, ex.input, `${file}#input`)) {
    console.error(e);
    totalErrors++;
  }
  for (const e of validate(c.outputSchema, ex.output, `${file}#output`)) {
    console.error(e);
    totalErrors++;
  }
  ex.errors.forEach((errEx, idx) => {
    for (const e of validate(c.errorSchema, errEx, `${file}#errors[${idx}]`)) {
      console.error(e);
      totalErrors++;
    }
  });
}

if (expectedTools.size > 0) {
  console.error("Missing tool contracts:", [...expectedTools].join(", "));
  totalErrors++;
}

if (totalErrors > 0) {
  console.error(`Contract validation FAILED with ${totalErrors} error(s).`);
  process.exit(1);
}
console.log(`Contract validation PASSED: ${files.length} MCP tool schemas and all examples valid.`);
