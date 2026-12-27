import { useEffect, useRef } from 'react';

export function useEventStream<T>(url: string, onData: (data: T) => void) {
  const handlerRef = useRef(onData);
  handlerRef.current = onData;

  useEffect(() => {
    const source = new EventSource(url);
    const handleMessage = (event: MessageEvent) => {
      try {
        handlerRef.current(JSON.parse(String(event.data)) as T);
      } catch {
        // 忽略无法解析的推送数据.
      }
    };
    source.addEventListener('message', handleMessage);
    return () => {
      source.removeEventListener('message', handleMessage);
      source.close();
    };
  }, [url]);
}
