(function () {
  "use strict";
  if (window.dockyard) {
    return;
  }

  var MAX_PENDING = 128;
  var MAX_CONTROL_PENDING = 32;
  // 取消 WebView 默认菜单，但保留事件传播以支持插件自定义菜单。
  window.addEventListener("contextmenu", function (event) {
    event.preventDefault();
  });

  var pending = new Map();
  var controlPending = new Map();
  var listeners = new Map();
  var seq = 0;
  var controlSeq = 0;
  var initData = null;
  var initResolvers = [];

  function makeError(message, code) {
    var err = new Error(message || "Dockyard RPC failed");
    if (typeof code === "number") {
      err.code = code;
    }
    return err;
  }

  function resolveInit(data) {
    initData = data;
    var resolvers = initResolvers;
    initResolvers = [];
    resolvers.forEach(function (resolve) {
      resolve(data);
    });
  }

  function cleanupItem(item) {
    if (item && typeof item.cleanup === "function") {
      try {
        item.cleanup();
      } catch (_err) {
        // ignore cleanup errors
      }
    }
  }

  function finishPending(id, handler) {
    var item = pending.get(id);
    if (!item) {
      return;
    }
    pending.delete(id);
    cleanupItem(item);
    handler(item);
  }

  function sendCancel(id, reason) {
    if (!initData) {
      return;
    }
    parent.postMessage(
      {
        type: "dockyard:rpc-cancel",
        protocol: initData.protocol,
        token: initData.token,
        id: id,
        reason: reason || ""
      },
      "*"
    );
  }

  function cancelCall(id, reason) {
    var item = pending.get(id);
    if (!item) {
      return false;
    }
    pending.delete(id);
    cleanupItem(item);
    sendCancel(id, reason);
    item.reject(makeError(reason || "调用已取消", -32005));
    return true;
  }

  function emit(name, payload) {
    var set = listeners.get(name);
    if (!set) {
      return;
    }
    Array.prototype.slice.call(set).forEach(function (handler) {
      try {
        handler(payload);
      } catch (_err) {
        // 事件处理器异常不应影响其他订阅者
      }
    });
  }

  function controlRequest(type, payload) {
    return new Promise(function (resolve, reject) {
      if (!initData) {
        reject(makeError("Dockyard bridge is not initialized", -32099));
        return;
      }
      if (controlPending.size >= MAX_CONTROL_PENDING) {
        reject(makeError("too many pending host requests", -32002));
        return;
      }
      var id = "ui-" + (++controlSeq);
      controlPending.set(id, { resolve: resolve, reject: reject });
      var msg = {
        type: type,
        protocol: initData.protocol,
        token: initData.token,
        id: id
      };
      if (payload && typeof payload === "object") {
        Object.keys(payload).forEach(function (key) {
          msg[key] = payload[key];
        });
      }
      parent.postMessage(msg, "*");
    });
  }

  window.addEventListener("message", function (event) {
    if (event.source !== window.parent) {
      return;
    }
    var msg = event.data;
    if (!msg || typeof msg !== "object" || typeof msg.type !== "string") {
      return;
    }
    if (msg.type === "dockyard:init") {
      if (msg.protocol !== "dockyard-ui/1" || typeof msg.token !== "string" || msg.token === "") {
        return;
      }
      if (initData && initData.token !== msg.token) {
        return;
      }
      resolveInit(msg);
      return;
    }
    if (!initData) {
      return;
    }
    if (msg.protocol !== initData.protocol || msg.token !== initData.token) {
      return;
    }
    if (msg.type === "dockyard:rpc-response" || msg.type === "dockyard:rpc-error") {
      finishPending(msg.id, function (item) {
        if (msg.type === "dockyard:rpc-response") {
          item.resolve(msg.result);
        } else {
          var info = msg.error || {};
          item.reject(makeError(info.message || "Dockyard RPC failed", info.code));
        }
      });
      return;
    }
    if (msg.type === "dockyard:rpc-stream") {
      var item = pending.get(msg.id);
      if (item && typeof item.onEvent === "function") {
        try {
          item.onEvent(msg.data, msg.seq);
        } catch (_err) {
          // 增量处理器异常不应中断调用
        }
      }
      return;
    }
    if (msg.type === "dockyard:event") {
      emit(msg.name, msg.payload);
      return;
    }
    if (msg.type === "dockyard:dialog-response" || msg.type === "dockyard:clipboard-response") {
      var control = controlPending.get(msg.id);
      if (!control) {
        return;
      }
      controlPending.delete(msg.id);
      if (msg.error) {
        var info = msg.error;
        var message = typeof info === "string" ? info : info.message || "宿主请求失败";
        control.reject(makeError(message, typeof info === "object" ? info.code : -32603));
      } else {
        control.resolve(msg.result === undefined ? null : msg.result);
      }
    }
  });

  function call(method, params, options) {
    options = options || {};
    if (!initData) {
      return Promise.reject(makeError("Dockyard bridge is not initialized", -32099));
    }
    var id;
    if (options.id !== undefined) {
      id = String(options.id);
      if (pending.has(id)) {
        return Promise.reject(makeError("duplicate call id: " + id, -32602));
      }
    } else {
      do {
        id = "rpc-" + (++seq);
      } while (pending.has(id));
    }
    if (pending.size >= MAX_PENDING) {
      return Promise.reject(makeError("too many pending calls", -32002));
    }
    var onEvent = null;
    if (typeof options.onEvent === "function") {
      onEvent = options.onEvent;
    } else if (typeof options.onDelta === "function") {
      onEvent = options.onDelta;
    }
    var stream = Boolean(options.stream || onEvent);

    var promise = new Promise(function (resolve, reject) {
      var signal = options.signal;
      var aborted = false;
      var item = {
        resolve: resolve,
        reject: reject,
        onEvent: onEvent,
        cleanup: null
      };
      if (signal) {
        if (signal.aborted) {
          reject(makeError("调用已取消", -32005));
          aborted = true;
          return;
        }
        var onAbort = function () {
          if (pending.get(id) !== item) {
            return;
          }
          pending.delete(id);
          cleanupItem(item);
          sendCancel(id, "aborted");
          reject(makeError("调用已取消", -32005));
        };
        if (typeof signal.addEventListener === "function") {
          signal.addEventListener("abort", onAbort, { once: true });
          item.cleanup = function () {
            signal.removeEventListener("abort", onAbort);
          };
        }
      }
      if (aborted) {
        return;
      }
      pending.set(id, item);
      var timeoutSeconds = options.timeoutSeconds !== undefined ? options.timeoutSeconds : options.timeout_seconds;
      var message = {
        type: "dockyard:rpc-request",
        protocol: initData.protocol,
        id: id,
        token: initData.token,
        method: method,
        params: params === undefined ? {} : params
      };
      if (typeof timeoutSeconds === "number" && isFinite(timeoutSeconds) && timeoutSeconds > 0) {
        message.timeout_seconds = timeoutSeconds;
      }
      if (stream) {
        message.stream = true;
      }
      parent.postMessage(message, "*");
    });

    promise.id = id;
    promise.cancel = function (reason) {
      return cancelCall(id, reason);
    };
    return promise;
  }

  function subscribe(method, params, options) {
    options = options || {};
    var callOptions = {
      timeoutSeconds: options.timeoutSeconds,
      timeout_seconds: options.timeout_seconds,
      signal: options.signal,
      stream: true,
      onEvent: function (data, seqNo) {
        if (typeof options.onDelta === "function") {
          options.onDelta(data, seqNo);
        }
        if (typeof options.onEvent === "function") {
          options.onEvent(data, seqNo);
        }
      }
    };
    var promise = call(method, params, callOptions);
    return {
      id: promise.id,
      promise: promise,
      cancel: function (reason) {
        return promise.cancel(reason);
      }
    };
  }

  function on(event, handler) {
    if (typeof event !== "string" || typeof handler !== "function") {
      return function () {};
    }
    var set = listeners.get(event);
    if (!set) {
      set = new Set();
      listeners.set(event, set);
    }
    set.add(handler);
    return function () {
      off(event, handler);
    };
  }

  function off(event, handler) {
    var set = listeners.get(event);
    if (!set) {
      return;
    }
    if (typeof handler === "function") {
      set.delete(handler);
    } else {
      set.clear();
    }
    if (set.size === 0) {
      listeners.delete(event);
    }
  }

  function chooseFile(options) {
    return controlRequest("dockyard:dialog-request", { kind: "open", options: options || {} });
  }

  function chooseFiles(options) {
    return controlRequest("dockyard:dialog-request", { kind: "open_multiple", options: options || {} });
  }

  function saveFile(options) {
    return controlRequest("dockyard:dialog-request", { kind: "save", options: options || {} });
  }

  window.dockyard = {
    ready: new Promise(function (resolve) {
      if (initData) {
        resolve(initData);
      } else {
        initResolvers.push(resolve);
      }
    }),
    info: function () {
      return initData;
    },
    call: call,
    cancel: function (idOrPromise, reason) {
      var id = idOrPromise;
      if (idOrPromise && typeof idOrPromise === "object" && idOrPromise.id) {
        id = idOrPromise.id;
      }
      return cancelCall(id, reason);
    },
    subscribe: subscribe,
    on: on,
    off: off,
    chooseFile: chooseFile,
    chooseFiles: chooseFiles,
    saveFile: saveFile,
    clipboard: {
      readText: function () {
        return controlRequest("dockyard:clipboard-request", { action: "read" });
      },
      writeText: function (text) {
        return controlRequest("dockyard:clipboard-request", {
          action: "write",
          text: text === undefined || text === null ? "" : String(text)
        });
      }
    }
  };
})();
