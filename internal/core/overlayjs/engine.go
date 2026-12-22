package overlayjs

import (
	"context"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

// All helpers are captured before executing user code. The script receives only
// a JSON-created JavaScript object and a primitive optional profile-name string;
// no Go objects/functions, filesystem, subprocess, networking or require loader.
func runEngine(ctx context.Context, req Request) (out []byte, err error) {
	if err = validateRequest(req); err != nil {
		return nil, err
	}
	defer func() {
		if recover() != nil {
			out = nil
			err = ErrScript
		}
		if ctx.Err() != nil {
			out = nil
			err = ErrTimeout
		}
	}()
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	// The engine's source-map parser can otherwise read paths in script comments.
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("overlay timeout") })
	defer stop()
	parseValue, e := vm.RunString("(function(parse) { return function(s) { return parse(s); }; })(JSON.parse)")
	if e != nil {
		return nil, ErrWorker
	}
	parse, ok := goja.AssertFunction(parseValue)
	if !ok {
		return nil, ErrWorker
	}
	conf, e := parse(goja.Undefined(), vm.ToValue(string(req.Config)))
	if e != nil {
		return nil, ErrInput
	}
	serializeValue, e := vm.RunString(serializer)
	if e != nil {
		return nil, ErrWorker
	}
	serialize, ok := goja.AssertFunction(serializeValue)
	if !ok {
		return nil, ErrWorker
	}
	// No console host hook. Common diagnostic calls are harmless no-ops and
	// cannot leak configuration or fill logs; actual errors are sanitized.
	if _, e = vm.RunString("var console = {log:function(){},info:function(){},warn:function(){},error:function(){},debug:function(){}};"); e != nil {
		return nil, ErrWorker
	}
	if _, e = vm.RunScript("overlay.js", req.Script); e != nil {
		return nil, ErrScript
	}
	main, ok := goja.AssertFunction(vm.Get("main"))
	if !ok {
		return nil, ErrScript
	}
	result, e := main(goja.Undefined(), conf, vm.ToValue(req.ProfileName))
	if e != nil {
		return nil, ErrScript
	}
	encoded, e := serialize(goja.Undefined(), result)
	if e != nil {
		return nil, ErrOutput
	}
	raw := []byte(encoded.String())
	if err := validateConfig(raw); err != nil {
		return nil, ErrOutput
	}
	return raw, nil
}

// The standard JSON.stringify drops undefined/functions/symbols, turns NaN and
// holes into null, and invokes user toJSON hooks. Instead explicitly visit own
// JSON data properties with captured intrinsics. Proxy traps can still execute
// JS, so serializing belongs to the same interrupted worker deadline.
const serializer = `(function() {
  const ownKeys = Reflect.ownKeys;
  const getDesc = Object.getOwnPropertyDescriptor;
  const getProto = Object.getPrototypeOf;
  const hasOwn = Object.prototype.hasOwnProperty;
  const apply = Reflect.apply;
  const plain = Object.prototype;
  const isArray = Array.isArray;
  const isFiniteNumber = Number.isFinite;
  const isInteger = Number.isInteger;
  const isSafeInteger = Number.isSafeInteger;
  const isSame = Object.is;
  const stringify = JSON.stringify;
  const Weak = WeakSet;
  const weakHas = WeakSet.prototype.has;
  const weakAdd = WeakSet.prototype.add;
  const weakDelete = WeakSet.prototype.delete;
  return function(value) {
    if (value === null || typeof value !== "object" || isArray(value)) throw Error("root");
    let result = "";
    let nodes = 0;
    const seen = new Weak();
    function add(part) {
      if (result.length + part.length > 1048576) throw Error("size");
      result += part;
    }
    function desc(obj, key) {
      const d = getDesc(obj, key);
      if (!d || !apply(hasOwn,d,["value"]) || !d.enumerable) throw Error("property");
      return d.value;
    }
    function visit(item, depth) {
      if (depth > 64 || ++nodes > 100000) throw Error("complexity");
      if (item === null) { add("null"); return; }
      switch (typeof item) {
        case "string":
        case "boolean":
          add(stringify(item)); return;
        case "number":
          if (!isFiniteNumber(item) || isSame(item, -0) || (isInteger(item) && !isSafeInteger(item))) throw Error("number");
          add(stringify(item)); return;
        case "object":
          break;
        default: throw Error("non-json");
      }
      if (apply(weakHas,seen,[item])) throw Error("cycle");
      apply(weakAdd,seen,[item]);
      const keys = ownKeys(item);
      if (isArray(item)) {
        const lengthDesc = getDesc(item, "length");
        if (!lengthDesc || !apply(hasOwn,lengthDesc,["value"])) throw Error("array length");
        const length = lengthDesc.value;
        if (!isSafeInteger(length) || length < 0 || length > 100000 || keys.length !== length + 1) throw Error("array shape");
        add("[");
        for (let i=0;i<length;i++) {
          if (i) add(",");
          visit(desc(item, ""+i), depth+1);
        }
        add("]");
      } else {
        const proto = getProto(item);
        if (proto !== plain && proto !== null) throw Error("non-plain object");
        add("{");
        for (let i=0;i<keys.length;i++) {
          const key = keys[i];
          if (typeof key !== "string") throw Error("symbol key");
          if (i) add(",");
          add(stringify(key)); add(":");
          visit(desc(item,key), depth+1);
        }
        add("}");
      }
      apply(weakDelete,seen,[item]);
    }
    visit(value, 0);
    return result;
  };
})()`
