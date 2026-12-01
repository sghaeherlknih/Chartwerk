/**
 * ChartScript: a small language for custom indicators and strategies.
 *
 *   // comments run to the end of the line
 *   fast = ema(close, 9)
 *   slow = ema(close, 21)
 *   plot(fast, "Fast", "#f9ad2b")
 *   buy(crossover(fast, slow))
 *   sell(crossunder(fast, slow))
 *
 * Every expression is a series with one value per bar (numbers are repeated for every bar), so
 * there are no loops and a script always ends. `x[n]` is x n bars ago. Conditions are true where
 * a value is a number other than 0. Missing values (before an average has enough bars) are NaN
 * and stay NaN through arithmetic; comparisons with NaN are false.
 *
 * This file holds the lexer and the parser (source → syntax tree). They never execute code and
 * enforce limits on size and nesting; the interpreter (interpreter.ts) evaluates the tree.
 */

export const MAX_SOURCE_LENGTH = 20_000;
/** Every token is at least one character long, so this matches the source limit. */
const MAX_TOKENS = MAX_SOURCE_LENGTH;
const MAX_DEPTH = 64;

/** A problem with its position; `code` selects the translated message, `detail` fills it in. */
export class ScriptError extends Error {
  constructor(
    readonly code: string,
    readonly line: number,
    readonly column: number,
    readonly detail: Record<string, string | number> = {},
  ) {
    super(`${code} at ${line}:${column}`);
  }
}

type TokenKind = "number" | "string" | "name" | "operator" | "newline" | "end";
type Token = { kind: TokenKind; text: string; line: number; column: number };

const OPERATORS = ["==", "!=", "<=", ">=", "+", "-", "*", "/", "%", "<", ">", "(", ")", "[", "]", ",", "=", "?", ":", ";"];

export function tokenize(source: string): Token[] {
  if (source.length > MAX_SOURCE_LENGTH) {
    throw new ScriptError("tooLong", 1, 1, { max: MAX_SOURCE_LENGTH });
  }
  const tokens: Token[] = [];
  let line = 1;
  let lineStart = 0;
  let i = 0;
  const push = (kind: TokenKind, text: string, start: number) => {
    tokens.push({ kind, text, line, column: start - lineStart + 1 });
    if (tokens.length > MAX_TOKENS) {
      throw new ScriptError("tooLong", line, 1, { max: MAX_SOURCE_LENGTH });
    }
  };
  while (i < source.length) {
    const char = source[i];
    if (char === "\n" || char === ";") {
      push("newline", char, i);
      i += 1;
      if (char === "\n") {
        line += 1;
        lineStart = i;
      }
    } else if (char === " " || char === "\t" || char === "\r") {
      i += 1;
    } else if (char === "/" && source[i + 1] === "/") {
      while (i < source.length && source[i] !== "\n") i += 1;
    } else if (/[0-9]/.test(char) || (char === "." && /[0-9]/.test(source[i + 1] ?? ""))) {
      const start = i;
      while (i < source.length && /[0-9]/.test(source[i])) i += 1;
      if (source[i] === ".") {
        i += 1;
        while (i < source.length && /[0-9]/.test(source[i])) i += 1;
      }
      push("number", source.slice(start, i), start);
    } else if (/[A-Za-z_]/.test(char)) {
      const start = i;
      while (i < source.length && /[A-Za-z0-9_]/.test(source[i])) i += 1;
      push("name", source.slice(start, i), start);
    } else if (char === '"') {
      const start = i;
      i += 1;
      while (i < source.length && source[i] !== '"' && source[i] !== "\n") i += 1;
      if (source[i] !== '"') {
        throw new ScriptError("unterminatedString", line, start - lineStart + 1);
      }
      push("string", source.slice(start + 1, i), start);
      i += 1;
    } else {
      const operator = OPERATORS.find((candidate) => source.startsWith(candidate, i));
      if (!operator) {
        throw new ScriptError("unexpectedCharacter", line, i - lineStart + 1, { character: char });
      }
      push("operator", operator, i);
      i += operator.length;
    }
  }
  push("end", "", i);
  return tokens;
}

export type Expression =
  | { kind: "number"; value: number; line: number; column: number }
  | { kind: "string"; value: string; line: number; column: number }
  | { kind: "name"; name: string; line: number; column: number }
  | { kind: "unary"; operator: "-" | "not"; operand: Expression; line: number; column: number }
  | { kind: "binary"; operator: string; left: Expression; right: Expression; line: number; column: number }
  | { kind: "conditional"; condition: Expression; then: Expression; otherwise: Expression; line: number; column: number }
  | { kind: "call"; name: string; args: Expression[]; line: number; column: number }
  | { kind: "history"; series: Expression; offset: number; line: number; column: number };

export type Statement =
  | { kind: "assign"; name: string; value: Expression; line: number; column: number }
  | { kind: "expression"; value: Expression; line: number; column: number };

export type Program = { statements: Statement[] };

const KEYWORDS = new Set(["and", "or", "not", "true", "false"]);

/** Parses source into a program; throws ScriptError with the position of the first problem. */
export function parse(source: string): Program {
  const tokens = tokenize(source);
  let position = 0;
  let depth = 0;
  const peek = () => tokens[position];
  const next = () => tokens[position++];
  const is = (text: string) => peek().kind === "operator" && peek().text === text;
  const isName = (text: string) => peek().kind === "name" && peek().text === text;
  const expect = (text: string) => {
    const token = next();
    if (token.text !== text || token.kind === "string") {
      throw new ScriptError("expected", token.line, token.column, { expected: text, found: describe(token) });
    }
    return token;
  };
  const enter = (token: Token) => {
    depth += 1;
    if (depth > MAX_DEPTH) {
      throw new ScriptError("tooDeep", token.line, token.column, { max: MAX_DEPTH });
    }
  };

  const expression = (): Expression => {
    enter(peek());
    try {
      return conditional();
    } finally {
      depth -= 1;
    }
  };
  const conditional = (): Expression => {
    const condition = or();
    if (!is("?")) return condition;
    next();
    const then = expression();
    expect(":");
    const otherwise = expression();
    return { kind: "conditional", condition, then, otherwise, line: condition.line, column: condition.column };
  };
  const binaryLevel = (operand: () => Expression, operators: string[], isWord = false) => (): Expression => {
    let left = operand();
    while (isWord ? operators.some(isName) : operators.some(is)) {
      const token = next();
      const right = operand();
      left = { kind: "binary", operator: token.text, left, right, line: token.line, column: token.column };
    }
    return left;
  };
  const unary = (): Expression => {
    if (is("-") || isName("not")) {
      const token = next();
      enter(token);
      try {
        const operand = unary();
        return { kind: "unary", operator: token.text === "-" ? "-" : "not", operand, line: token.line, column: token.column };
      } finally {
        depth -= 1;
      }
    }
    return postfix();
  };
  const postfix = (): Expression => {
    let value = primary();
    while (is("[")) {
      const token = next();
      const offsetToken = next();
      const offset = Number(offsetToken.text);
      if (offsetToken.kind !== "number" || !Number.isInteger(offset) || offset < 0 || offset > 5000) {
        throw new ScriptError("badOffset", offsetToken.line, offsetToken.column);
      }
      expect("]");
      value = { kind: "history", series: value, offset, line: token.line, column: token.column };
    }
    return value;
  };
  const primary = (): Expression => {
    const token = next();
    if (token.kind === "number") return { kind: "number", value: Number(token.text), line: token.line, column: token.column };
    if (token.kind === "string") return { kind: "string", value: token.text, line: token.line, column: token.column };
    if (token.kind === "name") {
      if (token.text === "true" || token.text === "false") return { kind: "number", value: token.text === "true" ? 1 : 0, line: token.line, column: token.column };
      if (KEYWORDS.has(token.text)) throw new ScriptError("unexpected", token.line, token.column, { found: token.text });
      if (is("(")) {
        next();
        const args: Expression[] = [];
        if (!is(")")) {
          do {
            args.push(expression());
          } while (is(",") && next());
        }
        expect(")");
        return { kind: "call", name: token.text, args, line: token.line, column: token.column };
      }
      return { kind: "name", name: token.text, line: token.line, column: token.column };
    }
    if (token.kind === "operator" && token.text === "(") {
      const inner = expression();
      expect(")");
      return inner;
    }
    throw new ScriptError("unexpected", token.line, token.column, { found: describe(token) });
  };

  const multiplicative = binaryLevel(unary, ["*", "/", "%"]);
  const additive = binaryLevel(multiplicative, ["+", "-"]);
  const comparison = binaryLevel(additive, ["<", "<=", ">", ">=", "==", "!="]);
  const and = binaryLevel(comparison, ["and"], true);
  const or = binaryLevel(and, ["or"], true);

  const statements: Statement[] = [];
  while (peek().kind !== "end") {
    if (peek().kind === "newline") {
      next();
      continue;
    }
    const start = peek();
    if (start.kind === "name" && !KEYWORDS.has(start.text) && tokens[position + 1]?.text === "=" && tokens[position + 1]?.kind === "operator") {
      next();
      next();
      statements.push({ kind: "assign", name: start.text, value: expression(), line: start.line, column: start.column });
    } else {
      statements.push({ kind: "expression", value: expression(), line: start.line, column: start.column });
    }
    const end = peek();
    if (end.kind !== "newline" && end.kind !== "end") {
      throw new ScriptError("expectedLineEnd", end.line, end.column, { found: describe(end) });
    }
  }
  return { statements };
}

function describe(token: Token): string {
  if (token.kind === "end") return "end";
  if (token.kind === "newline") return "line end";
  return token.kind === "string" ? `"${token.text}"` : token.text;
}
