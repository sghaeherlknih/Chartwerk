-- Symbols may now be US stocks such as F (Ford) or BRK.B (a share class after the dot), besides
-- crypto pairs such as BTCUSDT. The shape matches the backend's symbol check: 1 to 20 letters or
-- digits, or up to 15 with a class of up to 4 after one dot.
ALTER TABLE drawings DROP CONSTRAINT drawings_symbol_format;
ALTER TABLE drawings ADD CONSTRAINT drawings_symbol_format
    CHECK (symbol ~ '^([A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})$');

ALTER TABLE alerts DROP CONSTRAINT alerts_symbol_format;
ALTER TABLE alerts ADD CONSTRAINT alerts_symbol_format
    CHECK (symbol ~ '^([A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})$');

ALTER TABLE paper_orders DROP CONSTRAINT paper_orders_symbol_format;
ALTER TABLE paper_orders ADD CONSTRAINT paper_orders_symbol_format
    CHECK (symbol ~ '^([A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})$');

ALTER TABLE watchlists DROP CONSTRAINT watchlists_symbol_format;
ALTER TABLE watchlists ADD CONSTRAINT watchlists_symbol_format
    CHECK (array_to_string(symbols, ',') ~ '^(([A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})(,|$))*$');
