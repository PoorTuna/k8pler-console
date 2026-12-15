import * as _ from 'lodash-es';
import { NamespaceMetrics, NodeMetrics, PodMetrics } from '../../actions/ui';
import { coFetchJSON } from '../../co-fetch';
import { convertToBaseValue } from '../../components/utils/units';
import { k8sBasePath } from './k8s';

// The resource metrics API, served by metrics-server. k3s and k3d ship it out of
// the box, so it provides CPU and memory usage on clusters without Prometheus.
const METRICS_API = `${k8sBasePath}/apis/metrics.k8s.io/v1beta1`;

type Usage = { cpu: string; memory: string };
type NodeMetricsKind = { metadata: { name: string }; usage: Usage };
type PodMetricsKind = {
  metadata: { name: string; namespace: string };
  containers: { usage: Usage }[];
};

/** Converts a Kubernetes CPU quantity to cores. metrics-server reports nanocores, e.g. "12345n". */
export const parseCores = (quantity: string): number => {
  const [, value, unit] = /^([\d.]+)([nu])$/.exec(quantity) ?? [];
  if (unit) {
    return Number(value) / (unit === 'n' ? 1e9 : 1e6);
  }
  return Number(convertToBaseValue(quantity));
};

const parseBytes = (quantity: string): number => Number(convertToBaseValue(quantity));

export const toNodeMetrics = (items: NodeMetricsKind[]): Partial<NodeMetrics> => ({
  cpu: _.fromPairs(items.map((n) => [n.metadata.name, parseCores(n.usage.cpu)])),
  usedMemory: _.fromPairs(items.map((n) => [n.metadata.name, parseBytes(n.usage.memory)])),
});

export const toPodMetrics = (items: PodMetricsKind[]): PodMetrics => {
  const metrics: PodMetrics = { cpu: {}, memory: {} };
  items.forEach(({ metadata: { name, namespace }, containers }) => {
    _.set(
      metrics.cpu,
      [namespace, name],
      _.sumBy(containers, (c) => parseCores(c.usage.cpu)),
    );
    _.set(
      metrics.memory,
      [namespace, name],
      _.sumBy(containers, (c) => parseBytes(c.usage.memory)),
    );
  });
  return metrics;
};

export const toNamespaceMetrics = (items: PodMetricsKind[]): NamespaceMetrics => {
  const { cpu, memory } = toPodMetrics(items);
  const sumPods = (pods: Record<string, number>) => _.sum(_.values(pods));
  return { cpu: _.mapValues(cpu, sumPods), memory: _.mapValues(memory, sumPods) };
};

export const fetchNodeMetricsFromMetricsServer = (): Promise<Partial<NodeMetrics>> =>
  coFetchJSON(`${METRICS_API}/nodes`).then(({ items }) => toNodeMetrics(items));

export const fetchPodMetricsFromMetricsServer = (namespace?: string): Promise<PodMetrics> =>
  coFetchJSON(
    namespace ? `${METRICS_API}/namespaces/${namespace}/pods` : `${METRICS_API}/pods`,
  ).then(({ items }) => toPodMetrics(items));

export const fetchNamespaceMetricsFromMetricsServer = (): Promise<NamespaceMetrics> =>
  coFetchJSON(`${METRICS_API}/pods`).then(({ items }) => toNamespaceMetrics(items));
