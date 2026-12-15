import {
  parseCores,
  toNamespaceMetrics,
  toNodeMetrics,
  toPodMetrics,
} from '../../../public/module/k8s/metrics-server';

describe('metrics-server', () => {
  it('parses every CPU unit the resource metrics API uses', () => {
    expect(parseCores('250000000n')).toBeCloseTo(0.25);
    expect(parseCores('1500u')).toBeCloseTo(0.0015);
    expect(parseCores('500m')).toBeCloseTo(0.5);
    expect(parseCores('2')).toBe(2);
    expect(parseCores('0')).toBe(0);
  });

  it('indexes node usage by node name', () => {
    expect(
      toNodeMetrics([{ metadata: { name: 'k3s' }, usage: { cpu: '100m', memory: '2Ki' } }]),
    ).toEqual({ cpu: { k3s: 0.1 }, usedMemory: { k3s: 2048 } });
  });

  it('sums pod usage per namespace', () => {
    const pod = (name: string, namespace: string) => ({
      metadata: { name, namespace },
      containers: [{ usage: { cpu: '500m', memory: '1Ki' } }],
    });
    expect(toNamespaceMetrics([pod('a', 'x'), pod('b', 'x'), pod('c', 'y')])).toEqual({
      cpu: { x: 1, y: 0.5 },
      memory: { x: 2048, y: 1024 },
    });
  });

  it('sums container usage per pod, keeping dotted names intact', () => {
    expect(
      toPodMetrics([
        {
          metadata: { name: 'web.0', namespace: 'default' },
          containers: [
            { usage: { cpu: '250m', memory: '1Mi' } },
            { usage: { cpu: '250m', memory: '1Mi' } },
          ],
        },
      ]),
    ).toEqual({
      cpu: { default: { 'web.0': 0.5 } },
      memory: { default: { 'web.0': 2 * 1024 * 1024 } },
    });
  });
});
