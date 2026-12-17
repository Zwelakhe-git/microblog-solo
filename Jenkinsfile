// CI for microblog-solo. Same shape as the team's pipeline:
//   checkout -> which services changed? -> kaniko builds and pushes them
//   -> a bot commits the new image tags to deploy/values -> Argo CD deploys.
// Jenkins polls GitHub every minute (GitHub cannot send webhooks to your PC).

pipeline {
    agent {
        kubernetes {
            // A throwaway pod per build. "jnlp" (added by Jenkins) runs git and sh;
            // "kaniko" builds images without a Docker daemon.
            yaml '''
apiVersion: v1
kind: Pod
spec:
  containers:
  - name: kaniko
    image: gcr.io/kaniko-project/executor:debug
    command: ["sleep"]
    args: ["infinity"]
    resources:
      requests: { cpu: 250m, memory: 512Mi }
      limits: { memory: 2Gi }
'''
        }
    }

    triggers { pollSCM('* * * * *') }

    options {
        disableConcurrentBuilds()
        timeout(time: 30, unit: 'MINUTES')
        buildDiscarder(logRotator(numToKeepStr: '30'))
    }

    parameters {
        string(name: 'SERVICES', defaultValue: '',
               description: 'Space-separated services to build (e.g. "auth-service portal"). Empty = whatever changed.')
    }

    environment {
        // the registry container's own port; deploy/values use k3d-microblog-registry:5050,
        // which the cluster's nodes map to this same registry
        REGISTRY = 'k3d-microblog-registry:5000'
    }

    stages {
        stage('Detect changes') {
            steps {
                script {
                    def scmVars = checkout scm
                    env.REPO_URL = sh(returnStdout: true, script: 'git config --get remote.origin.url').trim()
                    env.TAG = sh(returnStdout: true,
                        script: 'echo "$(date +%Y%m%d-%H%M)-$(git rev-parse --short=7 HEAD)"').trim()

                    def subject = sh(returnStdout: true, script: 'git log -1 --pretty=%s').trim()
                    def services = params.SERVICES?.trim()
                    if (!services && subject.contains('[skip ci]')) {
                        echo "Commit by the CI bot (${subject}): nothing to build"
                        services = ''
                    } else if (!services) {
                        // everything that changed since the last successful build
                        def base = scmVars.GIT_PREVIOUS_SUCCESSFUL_COMMIT ?: 'HEAD~1'
                        services = sh(returnStdout: true, script: """
                            git diff --name-only ${base} HEAD 2>/dev/null || git diff --name-only HEAD~1 HEAD
                        """).readLines().collect { path ->
                            if (path.startsWith('services/')) { return path.split('/')[1] }
                            if (path.startsWith('portal/')) { return 'portal' }
                            return null
                        }.findAll { it }.unique().join(' ')
                    }
                    // Also build every service whose values file still says "tag: latest":
                    // CI never built it (created before Jenkins worked, or a missed commit).
                    if (!params.SERVICES?.trim() && !subject.contains('[skip ci]')) {
                        def neverBuilt = sh(returnStdout: true, script: '''
                            grep -l '^  tag: latest' deploy/values/*.yaml 2>/dev/null | xargs -r -n1 basename | sed 's/\\.yaml$//' || true
                        ''').readLines().collect { it.trim() }.findAll { it }
                        if (neverBuilt) { echo "Never built by CI: ${neverBuilt}" }
                        services = (services.tokenize(' ') + neverBuilt).unique().join(' ')
                    }
                    // keep only services that still exist (a delete also "changes" files)
                    env.BUILD_LIST = services.tokenize(' ').findAll { name ->
                        name == 'portal' ? fileExists('portal/Dockerfile') : fileExists("services/${name}/Dockerfile")
                    }.join(' ')
                    currentBuild.description = env.BUILD_LIST ? "${env.BUILD_LIST} @ ${env.TAG}" : 'nothing to build'
                    echo "To build: [${env.BUILD_LIST}] with tag ${env.TAG}"
                }
            }
        }

        stage('Build and push') {
            when { expression { env.BUILD_LIST } }
            steps {
                container('kaniko') {
                    sh '''
                        set -e
                        for name in $BUILD_LIST; do
                          if [ "$name" = portal ]; then dir=portal; else dir=services/$name; fi
                          echo "=== $name -> $REGISTRY/$name:$TAG"
                          /kaniko/executor \
                            --context="$PWD/$dir" --dockerfile="$PWD/$dir/Dockerfile" \
                            --destination="$REGISTRY/$name:$TAG" --destination="$REGISTRY/$name:latest" \
                            --insecure --skip-tls-verify --single-snapshot --snapshot-mode=redo --use-new-run \
                            --cleanup
                        done
                    '''
                }
            }
        }

        stage('Deploy (commit image tags)') {
            when { expression { env.BUILD_LIST } }
            steps {
                withCredentials([usernamePassword(credentialsId: 'github',
                        usernameVariable: 'GH_USER', passwordVariable: 'GH_TOKEN')]) {
                    sh '''
                        set -e
                        AUTH_URL=$(echo "$REPO_URL" | sed "s#https://#https://${GH_USER}:${GH_TOKEN}@#")
                        git config user.name  "microblog-solo-ci"
                        git config user.email "ci@microblog-solo.local"

                        for attempt in 1 2 3; do
                          git fetch -q "$AUTH_URL" main
                          git checkout -q -B ci-deploy FETCH_HEAD
                          for name in $BUILD_LIST; do
                            f=deploy/values/$name.yaml
                            [ -f "$f" ] || { echo "no $f, skipping"; continue; }
                            # first "  tag:" line = image.tag
                            sed -i -E "0,/^  tag:/s|^  tag:.*|  tag: \\"$TAG\\"|" "$f"
                          done
                          git add deploy/values
                          git diff --cached --quiet && { echo "tags unchanged"; exit 0; }
                          git commit -q -m "chore(ci): deploy $TAG ($BUILD_LIST) [skip ci]"
                          git push -q "$AUTH_URL" HEAD:main && { echo "deployed: $BUILD_LIST @ $TAG"; exit 0; }
                          echo "main moved on, retrying ($attempt)"
                        done
                        exit 1
                    '''
                }
            }
        }
    }
}
